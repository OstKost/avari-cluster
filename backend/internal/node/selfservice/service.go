package selfservice

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
)

var (
	ErrAuthorityUnavailable = errors.New("account authority unavailable")
	ErrProfileRejected      = errors.New("profile creation rejected")
)

type ActiveProfileCounter interface {
	ActiveProfileCount(ctx context.Context, accountID string) (int64, error)
}

type ProfileCreateCommand struct {
	OperationID string
	ProfileID   string
	AccountID   string
	OwnerID     string
	Protocol    string
	ProfileJSON string
}

type ProfileCreateResult struct {
	Status string // applied | rejected | pending
	Reason string
}

// ProfileCreator is the M04/M05 integration port. The returned status maps to
// reservation commit/release/pending; the same OperationID must be forwarded.
type ProfileCreator interface {
	CreateProfile(ctx context.Context, cmd ProfileCreateCommand) (ProfileCreateResult, error)
}

type BalanceReader interface {
	CurrentBalance(ctx context.Context, accountID string) (int64, error)
}

type Service struct {
	store   *Store
	counter ActiveProfileCounter
	creator ProfileCreator
	balance BalanceReader
}

func NewService(store *Store, counter ActiveProfileCounter, creator ProfileCreator) (*Service, error) {
	if store == nil {
		return nil, ErrInvalid
	}
	return &Service{store: store, counter: counter, creator: creator}, nil
}

func (s *Service) SetBalanceReader(reader BalanceReader) { s.balance = reader }

func (s *Service) activeCount(ctx context.Context, accountID string) (int64, error) {
	if s.counter == nil {
		return 0, nil
	}
	n, err := s.counter.ActiveProfileCount(ctx, accountID)
	if err != nil {
		return 0, errors.Join(ErrAuthorityUnavailable, err)
	}
	return n, nil
}

type LimitView struct {
	AccountID         string `json:"account_id"`
	Limit             int64  `json:"limit"`
	Unlimited         bool   `json:"unlimited"`
	ActiveProfiles    int64  `json:"active_profiles"`
	Reserved          int64  `json:"reserved"`
	Available         int64  `json:"available"`
	RolePolicyVersion string `json:"role_policy_version,omitempty"`
	Version           int64  `json:"version"`
}

func (s *Service) Limits(ctx context.Context, accountID string) (LimitView, error) {
	if !valid(accountID) {
		return LimitView{}, ErrInvalid
	}
	view := LimitView{AccountID: accountID}
	limit, err := s.store.GetLimit(ctx, accountID)
	if err == nil {
		view.Limit, view.Unlimited, view.Version, view.RolePolicyVersion = limit.LimitCount, limit.Unlimited, limit.Version, limit.RolePolicyVersion
	} else if !errors.Is(err, ErrNotFound) {
		return LimitView{}, err
	}
	reserved, err := s.store.ReservedCount(ctx, accountID)
	if err != nil {
		return LimitView{}, err
	}
	active, err := s.activeCount(ctx, accountID)
	if err != nil {
		return LimitView{}, err
	}
	view.Reserved, view.ActiveProfiles = reserved, active
	if !view.Unlimited {
		available := view.Limit - active - reserved
		if available < 0 {
			available = 0
		}
		view.Available = available
	}
	return view, nil
}

type CreateProfileInput struct {
	OperationID          string
	ExpectedLimitVersion int64
	ProfileID            string
	OwnerID              string
	Protocol             string
	ProfileJSON          json.RawMessage
	Now                  time.Time
}

type CreateProfileResult struct {
	ReservationID string `json:"reservation_id"`
	OperationID   string `json:"operation_id"`
	ProfileID     string `json:"profile_id"`
	Status        string `json:"status"`
	Reason        string `json:"reason,omitempty"`
}

func forbiddenSecretKey(key string) bool {
	norm := strings.ToLower(strings.ReplaceAll(strings.ReplaceAll(key, "_", ""), "-", ""))
	switch norm {
	case "privatekey", "password", "passphrase", "secret", "token", "authtoken", "config", "qr", "qrcode", "vpnkey", "apikey":
		return true
	}
	return false
}

func containsForbiddenSecrets(raw []byte) bool {
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return true
	}
	var walk func(any) bool
	walk = func(v any) bool {
		switch x := v.(type) {
		case map[string]any:
			for k, child := range x {
				if forbiddenSecretKey(k) || walk(child) {
					return true
				}
			}
		case []any:
			for _, child := range x {
				if walk(child) {
					return true
				}
			}
		}
		return false
	}
	return walk(value)
}

func (s *Service) CreateProfile(ctx context.Context, accountID string, in CreateProfileInput) (CreateProfileResult, error) {
	if !valid(accountID) || !valid(in.OperationID) || !valid(in.OwnerID) || !valid(in.Protocol) ||
		len(in.ProfileJSON) == 0 || containsForbiddenSecrets(in.ProfileJSON) || s.creator == nil {
		return CreateProfileResult{}, ErrInvalid
	}
	active, err := s.activeCount(ctx, accountID)
	if err != nil {
		return CreateProfileResult{}, err
	}
	now := in.Now
	if now.IsZero() {
		now = time.Now().UTC()
	}
	profileID := in.ProfileID
	if profileID == "" {
		id, err := uuid.NewRandom()
		if err != nil {
			return CreateProfileResult{}, err
		}
		profileID = id.String()
	}
	reservation, created, err := s.store.Reserve(ctx, ReserveRequest{
		AccountID: accountID, OperationID: in.OperationID, ActiveProfiles: active,
		ExpectedLimitVersion: in.ExpectedLimitVersion, Reason: "self-service create",
		TTL: DefaultReserveTTL, Now: now,
	})
	if err != nil {
		return CreateProfileResult{}, err
	}
	out := CreateProfileResult{
		ReservationID: reservation.ReservationID, OperationID: in.OperationID,
		ProfileID: profileID, Status: reservation.State,
	}
	if !created {
		// Idempotent replay: never submit a second profile creation.
		return out, nil
	}
	result, createErr := s.creator.CreateProfile(ctx, ProfileCreateCommand{
		OperationID: in.OperationID, ProfileID: profileID, AccountID: accountID,
		OwnerID: in.OwnerID, Protocol: in.Protocol, ProfileJSON: string(in.ProfileJSON),
	})
	if createErr != nil {
		if errors.Is(createErr, ErrProfileRejected) {
			_, _ = s.store.ReleaseReservation(ctx, in.OperationID, "rejected", now)
			out.Status = "released"
			return out, ErrProfileRejected
		}
		if _, err := s.store.MarkReservationPending(ctx, in.OperationID, now); err != nil {
			return CreateProfileResult{}, err
		}
		out.Status = "pending"
		out.Reason = createErr.Error()
		return out, nil
	}
	switch result.Status {
	case "applied", "committed":
		committed, err := s.store.CommitReservation(ctx, in.OperationID, now)
		if err != nil {
			return CreateProfileResult{}, err
		}
		out.Status = committed.State
	case "rejected":
		if _, err := s.store.ReleaseReservation(ctx, in.OperationID, result.Reason, now); err != nil {
			return CreateProfileResult{}, err
		}
		out.Status, out.Reason = "released", result.Reason
		return out, ErrProfileRejected
	default:
		if _, err := s.store.MarkReservationPending(ctx, in.OperationID, now); err != nil {
			return CreateProfileResult{}, err
		}
		out.Status, out.Reason = "pending", result.Reason
	}
	return out, nil
}

type CreateRequestInput struct {
	OperationID          string
	RequestedProfileJSON json.RawMessage
	Reason               string
	Device               string
	Now                  time.Time
}

func (s *Service) CreateRequest(ctx context.Context, accountID string, in CreateRequestInput) (ProfileRequest, bool, error) {
	if !valid(accountID) || !valid(in.OperationID) || !valid(in.Reason) || len(in.RequestedProfileJSON) == 0 ||
		containsForbiddenSecrets(in.RequestedProfileJSON) {
		return ProfileRequest{}, false, ErrInvalid
	}
	limitSnapshot := "{}"
	if limit, err := s.store.GetLimit(ctx, accountID); err == nil {
		raw, _ := json.Marshal(map[string]any{"limit": limit.LimitCount, "unlimited": limit.Unlimited, "version": limit.Version})
		limitSnapshot = string(raw)
	} else if !errors.Is(err, ErrNotFound) {
		return ProfileRequest{}, false, err
	}
	var balancePtr *int64
	if s.balance != nil {
		balance, err := s.balance.CurrentBalance(ctx, accountID)
		if err != nil {
			return ProfileRequest{}, false, errors.Join(ErrAuthorityUnavailable, err)
		}
		balancePtr = &balance
	}
	return s.store.CreateRequest(ctx, ProfileRequest{
		AccountID: accountID, OperationID: in.OperationID, RequestedProfileJSON: string(in.RequestedProfileJSON),
		Reason: in.Reason, Device: in.Device, BalanceSnapshotMinor: balancePtr, LimitSnapshotJSON: limitSnapshot,
		Now: in.Now,
	})
}

func (s *Service) OwnRequests(ctx context.Context, accountID, status string, cursor, limit int) ([]ProfileRequest, error) {
	if !valid(accountID) {
		return nil, ErrInvalid
	}
	return s.store.ListRequests(ctx, accountID, status, cursor, limit)
}

func (s *Service) OwnRequest(ctx context.Context, accountID, requestID string) (ProfileRequest, error) {
	request, err := s.store.GetRequest(ctx, requestID)
	if err != nil {
		return ProfileRequest{}, err
	}
	if request.AccountID != accountID {
		return ProfileRequest{}, ErrNotFound
	}
	return request, nil
}

func (s *Service) AdminLimit(ctx context.Context, accountID string) (LimitView, error) {
	return s.Limits(ctx, accountID)
}

func (s *Service) AdminUpdateLimit(ctx context.Context, accountID, operationID, actor string, expectedVersion, limitCount int64, unlimited bool, reason string, now time.Time) (LimitView, error) {
	if !valid(accountID) || !valid(operationID) || !valid(actor) || !valid(reason) || expectedVersion < 1 || (!unlimited && limitCount < 0) {
		return LimitView{}, ErrInvalid
	}
	active, err := s.activeCount(ctx, accountID)
	if err != nil {
		return LimitView{}, err
	}
	if _, err := s.store.UpdateLimit(ctx, UpdateLimitRequest{
		AccountID: accountID, LimitCount: limitCount, Unlimited: unlimited,
		ExpectedVersion: expectedVersion, ActiveProfiles: active, Actor: actor,
		Reason: reason, OperationID: operationID, Now: now,
	}); err != nil {
		return LimitView{}, err
	}
	return s.Limits(ctx, accountID)
}

func (s *Service) AdminRequests(ctx context.Context, status string, cursor, limit int) ([]ProfileRequest, error) {
	return s.store.ListRequests(ctx, "", status, cursor, limit)
}

func (s *Service) AdminDecideRequest(ctx context.Context, requestID string, req DecideRequest) (ProfileRequest, *Grant, error) {
	if !valid(requestID) || !valid(req.OperationID) || !valid(req.DecidedBy) || !valid(req.Reason) || req.ExpectedVersion < 1 {
		return ProfileRequest{}, nil, ErrInvalid
	}
	return s.store.DecideRequest(ctx, requestID, req)
}
