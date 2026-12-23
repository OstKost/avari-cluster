package telegrambot

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/OstKost/avari-cluster/backend/internal/node/trust"
	"github.com/go-jose/go-jose/v4"
)

const (
	maxGrantExportBytes          = 8 << 20
	maxChallengeBytes            = 256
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

type trustRefreshResult struct {
	Cluster   string        `json:"cluster"`
	NodeID    string        `json:"node_id"`
	Events    int           `json:"events"`
	ExpiresAt time.Time     `json:"expires_at"`
	TTL       time.Duration `json:"-"`
}

// registrationRequest is the safe Web Admin/operator registration projection.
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
	Refresh(context.Context) (trustRefreshResult, error)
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
	cfg         AdminConfig
	baseURL     string
	ttl         time.Duration
	client      *http.Client
	authority   ed25519.PrivateKey
	public      ed25519.PublicKey
	now         func() time.Time
	refreshLock sync.Mutex
}

func newAdminTrust(cfg AdminConfig) (*adminTrust, error) {
	if err := validatePrivateFile(cfg.OperatorKeyFile, "operator key"); err != nil {
		return nil, err
	}
	if err := validatePrivateFile(cfg.AuthorityKeyFile, "authority key"); err != nil {
		return nil, err
	}
	if err := validateIssuerDBFile(cfg.IssuerDBFile); err != nil {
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
	key, err := loadAuthorityKey(cfg.AuthorityKeyFile)
	if err != nil {
		return nil, err
	}
	pub := key.Public().(ed25519.PublicKey)
	// Fail at startup if the issuer journal is absent, uninitialized, belongs
	// to another cluster/authority, or has unsafe/damaged state.
	reg, err := trust.OpenMembershipIssuer(cfg.IssuerDBFile, cfg.Cluster, pub)
	if err != nil {
		return nil, fmt.Errorf("open issuer journal: %w", err)
	}
	if err := reg.Close(); err != nil {
		return nil, fmt.Errorf("close issuer journal: %w", err)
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
	return &adminTrust{
		cfg:       cfg,
		baseURL:   cfg.NodeURL,
		ttl:       time.Duration(cfg.CheckpointTTLSeconds) * time.Second,
		client:    client,
		authority: key,
		public:    pub,
		now:       time.Now,
	}, nil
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

func validateIssuerDBFile(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return fmt.Errorf("stat issuer journal: %w", err)
	}
	if !info.Mode().IsRegular() {
		return errors.New("issuer journal must be a regular file")
	}
	if info.Mode().Perm()&0007 != 0 {
		return errors.New("issuer journal must not be accessible to other users")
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

func loadAuthorityKey(path string) (ed25519.PrivateKey, error) {
	raw, err := readBoundedFile(path, maxPrivateFileBytes)
	if err != nil {
		return nil, fmt.Errorf("read authority key: %w", err)
	}
	block, rest := pem.Decode(raw)
	if block == nil || block.Type != "PRIVATE KEY" || len(bytes.TrimSpace(rest)) != 0 {
		return nil, errors.New("authority key must be a single PEM PRIVATE KEY")
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, errors.New("parse authority key failed")
	}
	key, ok := parsed.(ed25519.PrivateKey)
	if !ok || len(key) != ed25519.PrivateKeySize {
		return nil, errors.New("authority key must be Ed25519")
	}
	return key, nil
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

func (a *adminTrust) Refresh(ctx context.Context) (trustRefreshResult, error) {
	a.refreshLock.Lock()
	defer a.refreshLock.Unlock()

	exportRaw, err := a.getBytes(ctx, "/admin/v1/trust/grants/export", maxGrantExportBytes)
	if err != nil {
		return trustRefreshResult{}, err
	}
	var events []string
	if err := json.Unmarshal(exportRaw, &events); err != nil || len(events) > 10000 {
		return trustRefreshResult{}, newAdminError(err, "Node вернул некорректный экспорт grants.")
	}
	reg, err := trust.OpenMembershipIssuer(a.cfg.IssuerDBFile, a.cfg.Cluster, a.public)
	if err != nil {
		return trustRefreshResult{}, newAdminError(err, "Не удалось открыть offline-журнал издателя.")
	}
	defer reg.Close()
	for _, rawEvent := range events {
		event := strings.TrimSpace(rawEvent)
		if event == "" || len(event) > 65536 {
			return trustRefreshResult{}, newAdminError(nil, "Node вернул некорректное событие grants.")
		}
		if err := reg.ApplyGrantEvent(ctx, event); err != nil {
			if errors.Is(err, trust.ErrUnauthorized) {
				return trustRefreshResult{}, newAdminError(err, "Node вернул событие grants с неверной подписью или из другого кластера.")
			}
			return trustRefreshResult{}, newAdminError(err, "Не удалось синхронизировать журнал издателя с событиями Node.")
		}
	}
	challengeRaw, err := a.getBytes(ctx, "/admin/v1/trust/challenge", maxChallengeBytes)
	if err != nil {
		return trustRefreshResult{}, err
	}
	challenge := strings.TrimSpace(string(challengeRaw))
	if challenge == "" || len(challenge) > 128 {
		return trustRefreshResult{}, newAdminError(nil, "Node вернул некорректный challenge.")
	}
	now := a.now().UTC().Truncate(time.Second)
	fields, err := reg.CheckpointPayload(ctx, a.cfg.NodeID, challenge, now, a.ttl)
	if err != nil {
		if errors.Is(err, trust.ErrUnauthorized) {
			return trustRefreshResult{}, newAdminError(err, "Не удалось подготовить checkpoint: проверьте cluster, node_id, authority key и issuer DB.")
		}
		return trustRefreshResult{}, newAdminError(err, "Не удалось подготовить checkpoint по журналу издателя.")
	}
	token, err := signCheckpoint(a.authority, fields)
	if err != nil {
		return trustRefreshResult{}, newAdminError(err, "Не удалось подписать checkpoint authority-ключом.")
	}
	code, _, err := a.doHTTP(ctx, http.MethodPost, "/admin/v1/trust/checkpoint", "application/jose", []byte(token), maxSmallResponseBytes)
	if err != nil {
		return trustRefreshResult{}, err
	}
	switch code {
	case http.StatusNoContent, http.StatusOK:
	case http.StatusForbidden, http.StatusUnauthorized:
		return trustRefreshResult{}, newAdminError(nil, "Node отклонил checkpoint (%d). Проверьте authority key, cluster и node_id.", code)
	case http.StatusConflict:
		return trustRefreshResult{}, newAdminError(nil, "Node отклонил checkpoint как устаревший (409): история grants изменилась, повторите /trust_refresh.")
	default:
		return trustRefreshResult{}, newAdminError(nil, "Node вернул HTTP %d при доставке checkpoint.", code)
	}
	return trustRefreshResult{
		Cluster:   a.cfg.Cluster,
		NodeID:    a.cfg.NodeID,
		Events:    len(events),
		ExpiresAt: now.Add(a.ttl),
		TTL:       a.ttl,
	}, nil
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
				return registrationRequest{}, newAdminError(nil, "Trust checkpoint устарел. Выполните /trust_refresh и повторите команду.")
			}
			return registrationRequest{}, newAdminError(nil, "Node отклонил operator mTLS (403). Проверьте сертификат и ключ оператора.")
		case http.StatusNotFound:
			return registrationRequest{}, newAdminError(nil, "Заявка не найдена.")
		case http.StatusConflict:
			return registrationRequest{}, newAdminError(nil, "Заявка уже обработана с противоположным решением.")
		case http.StatusServiceUnavailable:
			if operatorErrorCode(raw) == "registration_unavailable" {
				return registrationRequest{}, newAdminError(nil, "Node не может выдать baseline grants: не настроен registration issuer.")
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

func signCheckpoint(key ed25519.PrivateKey, fields []any) (string, error) {
	payload, err := json.Marshal(fields)
	if err != nil {
		return "", err
	}
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.EdDSA, Key: key}, (&jose.SignerOptions{}).WithType(jose.ContentType(trust.CheckpointType)))
	if err != nil {
		return "", err
	}
	signed, err := signer.Sign(payload)
	if err != nil {
		return "", err
	}
	return signed.CompactSerialize()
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
