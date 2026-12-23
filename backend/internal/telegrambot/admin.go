package telegrambot

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

const (
	maxSmallResponseBytes        = 4 << 10
	maxRegistrationListBytes     = 1 << 20
	maxRegistrationResponseBytes = 64 << 10
	maxRegistrationRequests      = 1000
	maxPrivateFileBytes          = 64 << 10
	maxPublicFileBytes           = 1 << 20
)

type trustStatus struct {
	Fresh bool `json:"fresh"`
}

// registrationRequest is the safe Admin/operator registration projection.
// It contains no password hashes or internal account secrets.
type registrationRequest struct {
	ID            string `json:"id"`
	Subject       string `json:"subject"`
	Username      string `json:"username,omitempty"`
	Name          string `json:"name,omitempty"`
	Kind          string `json:"kind"`
	Status        string `json:"status"`
	CreatedAt     string `json:"created_at"`
	DecidedAt     string `json:"decided_at,omitempty"`
	DecidedBy     string `json:"decided_by,omitempty"`
	Reason        string `json:"reason,omitempty"`
	RequestedRole string `json:"requested_role"`
}

// trustAdminService is the minimal admin Node API used by Bot command
// handling. Tests replace it with a fake; production uses adminTrust.
type trustAdminService interface {
	Status(context.Context) (trustStatus, error)
	ListRegistrations(context.Context) ([]registrationRequest, error)
	DecideRegistration(context.Context, string, string, string, string) (registrationRequest, error)
}

// adminError carries a safe message suitable for both Telegram replies and
// logs. The cause is retained for errors.Is/As checks but never rendered.
type adminError struct {
	message string
	cause   error
}

func (e *adminError) Error() string { return e.message }
func (e *adminError) Unwrap() error { return e.cause }

func newAdminError(cause error, format string, args ...any) error {
	return &adminError{message: fmt.Sprintf(format, args...), cause: cause}
}

func publicAdminErrorMessage(err error) string {
	var target *adminError
	if errors.As(err, &target) {
		return target.message
	}
	return "операция не выполнена"
}

type adminTrust struct {
	cfg     AdminConfig
	baseURL string
	client  *http.Client
}

func newAdminTrust(cfg AdminConfig) (*adminTrust, error) {
	if err := validatePrivateFile(cfg.OperatorKeyFile, "operator key"); err != nil {
		return nil, err
	}
	caPEM, err := readBoundedFile(cfg.CAFile, maxPublicFileBytes)
	if err != nil {
		return nil, fmt.Errorf("read admin ca_file: %w", err)
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(caPEM) {
		return nil, errors.New("admin ca_file does not contain PEM certificates")
	}
	cert, err := tls.LoadX509KeyPair(cfg.OperatorCertFile, cfg.OperatorKeyFile)
	if err != nil {
		return nil, fmt.Errorf("load operator client certificate: %w", err)
	}
	tlsConfig := &tls.Config{
		MinVersion:   tls.VersionTLS13,
		RootCAs:      roots,
		Certificates: []tls.Certificate{cert},
		ServerName:   cfg.ServerName,
	}
	transport := &http.Transport{
		Proxy:           nil,
		TLSClientConfig: tlsConfig,
	}
	client := &http.Client{
		Transport: transport,
		Timeout:   time.Duration(cfg.RequestTimeoutSeconds) * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	return &adminTrust{cfg: cfg, baseURL: cfg.NodeURL, client: client}, nil
}

func validatePrivateFile(path, name string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return fmt.Errorf("stat %s: %w", name, err)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%s must be a regular file", name)
	}
	if info.Mode().Perm()&0077 != 0 {
		return fmt.Errorf("%s must not be accessible to group or other users", name)
	}
	if info.Size() <= 0 || info.Size() > maxPrivateFileBytes {
		return fmt.Errorf("%s has invalid size", name)
	}
	return nil
}

func readBoundedFile(path string, max int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, max+1))
	if err != nil {
		return nil, err
	}
	if int64(len(raw)) > max {
		return nil, errors.New("file too large")
	}
	return raw, nil
}

func (a *adminTrust) Status(ctx context.Context) (trustStatus, error) {
	code, _, err := a.doHTTP(ctx, http.MethodGet, "/ready/trust", "", nil, maxSmallResponseBytes)
	if err != nil {
		return trustStatus{}, err
	}
	switch code {
	case http.StatusNoContent:
		return trustStatus{Fresh: true}, nil
	case http.StatusServiceUnavailable:
		return trustStatus{Fresh: false}, nil
	case http.StatusForbidden, http.StatusUnauthorized:
		return trustStatus{}, newAdminError(nil, "Node отклонил operator mTLS (%d). Проверьте сертификат и ключ оператора.", code)
	default:
		return trustStatus{}, newAdminError(nil, "Node вернул неожиданный HTTP %d при проверке trust.", code)
	}
}

func (a *adminTrust) ListRegistrations(ctx context.Context) ([]registrationRequest, error) {
	raw, err := a.getBytes(ctx, "/admin/v1/registrations", maxRegistrationListBytes)
	if err != nil {
		return nil, err
	}
	var out struct {
		Requests []registrationRequest `json:"requests"`
	}
	if err := json.Unmarshal(raw, &out); err != nil || len(out.Requests) > maxRegistrationRequests {
		return nil, newAdminError(err, "Node вернул некорректный список заявок.")
	}
	if out.Requests == nil {
		out.Requests = []registrationRequest{}
	}
	return out.Requests, nil
}

func (a *adminTrust) DecideRegistration(ctx context.Context, requestID, decision, reason, actor string) (registrationRequest, error) {
	if !validRegistrationRequestID(requestID) {
		return registrationRequest{}, newAdminError(nil, "Некорректный ID заявки.")
	}
	if decision != "approve" && decision != "reject" {
		return registrationRequest{}, newAdminError(nil, "Некорректное решение по заявке.")
	}
	reason = strings.TrimSpace(reason)
	if len(reason) > 512 || (decision == "reject" && reason == "") {
		return registrationRequest{}, newAdminError(nil, "Причина отклонения обязательна и не должна превышать 512 байт.")
	}
	if actor == "" || len(actor) > 128 {
		return registrationRequest{}, newAdminError(nil, "Некорректный идентификатор администратора.")
	}
	payload := map[string]string{"decision": decision, "actor": actor}
	if reason != "" {
		payload["reason"] = reason
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return registrationRequest{}, newAdminError(err, "Не удалось подготовить запрос к Node.")
	}
	path := "/admin/v1/registrations/" + url.PathEscape(requestID) + "/decision"
	code, raw, err := a.doHTTP(ctx, http.MethodPost, path, "application/json", body, maxRegistrationResponseBytes)
	if err != nil {
		return registrationRequest{}, err
	}
	if code != http.StatusOK {
		switch code {
		case http.StatusBadRequest:
			return registrationRequest{}, newAdminError(nil, "Node отклонил решение по заявке как некорректное (400).")
		case http.StatusForbidden:
			if operatorErrorCode(raw) == "stale_trust" {
				return registrationRequest{}, newAdminError(nil, "Trust checkpoint устарел. Обновите его через Admin (Trust) или offline CLI и повторите команду.")
			}
			return registrationRequest{}, newAdminError(nil, "Node отклонил operator mTLS (403). Проверьте сертификат и ключ оператора.")
		case http.StatusNotFound:
			return registrationRequest{}, newAdminError(nil, "Заявка не найдена.")
		case http.StatusConflict:
			return registrationRequest{}, newAdminError(nil, "Заявка уже обработана с противоположным решением.")
		case http.StatusServiceUnavailable:
			if operatorErrorCode(raw) == "registration_unavailable" {
				return registrationRequest{}, newAdminError(nil, "Node не может обработать заявку на регистрацию (503 registration_unavailable).")
			}
			return registrationRequest{}, newAdminError(nil, "Node временно недоступен для обработки заявки (503).")
		default:
			return registrationRequest{}, newAdminError(nil, "Node вернул неожиданный HTTP %d при обработке заявки.", code)
		}
	}
	var out struct {
		Request registrationRequest `json:"request"`
	}
	if err := json.Unmarshal(raw, &out); err != nil || !validRegistrationRequestID(out.Request.ID) {
		return registrationRequest{}, newAdminError(err, "Node вернул некорректный ответ по заявке.")
	}
	return out.Request, nil
}

func operatorErrorCode(raw []byte) string {
	var body struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if json.Unmarshal(raw, &body) != nil {
		return ""
	}
	return body.Error.Code
}

func validRegistrationRequestID(value string) bool {
	if value == "" || len(value) > 128 {
		return false
	}
	for i := 0; i < len(value); i++ {
		ch := value[i]
		if (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9') ||
			ch == '.' || ch == '_' || ch == '-' {
			continue
		}
		return false
	}
	return true
}

func (a *adminTrust) getBytes(ctx context.Context, path string, max int64) ([]byte, error) {
	code, body, err := a.doHTTP(ctx, http.MethodGet, path, "", nil, max)
	if err != nil {
		return nil, err
	}
	if code == http.StatusForbidden || code == http.StatusUnauthorized {
		return nil, newAdminError(nil, "Node отклонил operator mTLS (%d). Проверьте сертификат и ключ оператора.", code)
	}
	if code != http.StatusOK {
		return nil, newAdminError(nil, "Node вернул HTTP %d при запросе %s.", code, path)
	}
	return body, nil
}

func (a *adminTrust) doHTTP(ctx context.Context, method, path, contentType string, body []byte, max int64) (int, []byte, error) {
	request, err := http.NewRequestWithContext(ctx, method, a.baseURL+path, bytes.NewReader(body))
	if err != nil {
		return 0, nil, newAdminError(err, "Не удалось подготовить запрос к Node.")
	}
	request.Header.Set("Accept", "*/*")
	if contentType != "" {
		request.Header.Set("Content-Type", contentType)
	}
	response, err := a.client.Do(request)
	if err != nil {
		if ctx.Err() != nil {
			return 0, nil, newAdminError(err, "Запрос к Node отменён.")
		}
		return 0, nil, newAdminError(err, "Не удалось связаться с Node по operator mTLS.")
	}
	defer response.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(response.Body, max+1))
	if err != nil {
		return 0, nil, newAdminError(err, "Не удалось прочитать ответ Node.")
	}
	if int64(len(raw)) > max {
		return 0, nil, newAdminError(nil, "Node вернул слишком большой ответ.")
	}
	return response.StatusCode, raw, nil
}
