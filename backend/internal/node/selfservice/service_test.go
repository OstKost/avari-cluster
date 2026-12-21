package selfservice

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

type fakeCounter struct {
	counts map[string]int64
	err    error
}

func (f *fakeCounter) ActiveProfileCount(_ context.Context, accountID string) (int64, error) {
	if f.err != nil {
		return 0, f.err
	}
	return f.counts[accountID], nil
}

type fakeCreator struct {
	result ProfileCreateResult
	err    error
	calls  []ProfileCreateCommand
}

func (f *fakeCreator) CreateProfile(_ context.Context, cmd ProfileCreateCommand) (ProfileCreateResult, error) {
	f.calls = append(f.calls, cmd)
	if f.err != nil {
		return ProfileCreateResult{}, f.err
	}
	return f.result, nil
}

type fakeBalance struct{ balance int64 }

func (f fakeBalance) CurrentBalance(context.Context, string) (int64, error) { return f.balance, nil }

func newSelfService(t *testing.T, counter ActiveProfileCounter, creator ProfileCreator) (*Service, *Store, *sql.DB) {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "selfservice-svc.db"))
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { db.Close() })
	store, err := Open(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	service, err := NewService(store, counter, creator)
	if err != nil {
		t.Fatal(err)
	}
	return service, store, db
}

func TestCreateProfileWithinLimitIdempotentAndLimitExceeded(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	counter := &fakeCounter{counts: map[string]int64{"acc": 0}}
	creator := &fakeCreator{result: ProfileCreateResult{Status: "applied"}}
	service, store, _ := newSelfService(t, counter, creator)
	if _, err := store.EnsureLimit(ctx, "acc", []string{RoleStandard}, "admin", now); err != nil {
		t.Fatal(err)
	}
	input := CreateProfileInput{
		OperationID: "op-create-1", ExpectedLimitVersion: 1, ProfileID: "prof-new",
		OwnerID: "node-a", Protocol: "awg", ProfileJSON: json.RawMessage(`{"name":"phone","protocol":"awg","owner_id":"node-a"}`), Now: now,
	}
	result, err := service.CreateProfile(ctx, "acc", input)
	if err != nil || result.Status != "committed" || result.ProfileID != "prof-new" || len(creator.calls) != 1 {
		t.Fatalf("create profile: %+v calls=%v err=%v", result, creator.calls, err)
	}
	if creator.calls[0].OperationID != "op-create-1" {
		t.Fatalf("operation id not forwarded: %+v", creator.calls[0])
	}
	// Repeat same operation is idempotent and does not call the creator again.
	again, err := service.CreateProfile(ctx, "acc", input)
	if err != nil || again.ReservationID != result.ReservationID || len(creator.calls) != 1 {
		t.Fatalf("repeat create: %+v calls=%d err=%v", again, len(creator.calls), err)
	}
	// Limit is now full when 6 active profiles exist externally.
	counter.counts["acc"] = 6
	if _, err := service.CreateProfile(ctx, "acc", CreateProfileInput{
		OperationID: "op-create-full", ExpectedLimitVersion: 1, OwnerID: "node-a", Protocol: "awg",
		ProfileJSON: json.RawMessage(`{"name":"x"}`), Now: now,
	}); !errors.Is(err, ErrLimitExceeded) {
		t.Fatalf("expected limit exceeded, got %v", err)
	}
	if len(creator.calls) != 1 {
		t.Fatalf("creator called for over-limit request")
	}
	// Stale limit version conflicts before reservation.
	counter.counts["acc"] = 0
	if _, err := service.CreateProfile(ctx, "acc", CreateProfileInput{
		OperationID: "op-stale", ExpectedLimitVersion: 99, OwnerID: "node-a", Protocol: "awg",
		ProfileJSON: json.RawMessage(`{"name":"x"}`), Now: now,
	}); !errors.Is(err, ErrVersionConflict) {
		t.Fatalf("expected version conflict, got %v", err)
	}
	// Secrets are rejected without reserving.
	if _, err := service.CreateProfile(ctx, "acc", CreateProfileInput{
		OperationID: "op-secret", ExpectedLimitVersion: 1, OwnerID: "node-a", Protocol: "awg",
		ProfileJSON: json.RawMessage(`{"name":"x","private_key":"leak"}`), Now: now,
	}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("expected secret rejection, got %v", err)
	}
	if reserved, _ := store.ReservedCount(ctx, "acc"); reserved != 0 {
		t.Fatalf("rejected requests left reservations: %d", reserved)
	}
}

func TestCreateProfilePendingRejectedAndUnknownOutcome(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	counter := &fakeCounter{counts: map[string]int64{"acc": 0}}
	creator := &fakeCreator{result: ProfileCreateResult{Status: "pending", Reason: "authority timeout"}}
	service, store, _ := newSelfService(t, counter, creator)
	if _, err := store.EnsureLimit(ctx, "acc", []string{RoleStandard}, "admin", now); err != nil {
		t.Fatal(err)
	}
	input := CreateProfileInput{
		OperationID: "op-pending", ExpectedLimitVersion: 1, OwnerID: "node-a", Protocol: "awg",
		ProfileJSON: json.RawMessage(`{"name":"x"}`), Now: now,
	}
	result, err := service.CreateProfile(ctx, "acc", input)
	if err != nil || result.Status != "pending" {
		t.Fatalf("pending create: %+v err=%v", result, err)
	}
	var state string
	if err := store.db.QueryRowContext(ctx, `SELECT state FROM limit_reservations WHERE operation_id='op-pending'`).Scan(&state); err != nil || state != "pending" {
		t.Fatalf("reservation state=%s err=%v", state, err)
	}
	// Transport error also stays pending, not confirmed.
	creator.result = ProfileCreateResult{}
	creator.err = errors.New("connection reset")
	result, err = service.CreateProfile(ctx, "acc", CreateProfileInput{
		OperationID: "op-unknown", ExpectedLimitVersion: 1, OwnerID: "node-a", Protocol: "awg",
		ProfileJSON: json.RawMessage(`{"name":"y"}`), Now: now,
	})
	if err != nil || result.Status != "pending" {
		t.Fatalf("unknown outcome: %+v err=%v", result, err)
	}
	// Final rejection releases the reservation.
	creator.err = nil
	creator.result = ProfileCreateResult{Status: "rejected", Reason: "denied"}
	result, err = service.CreateProfile(ctx, "acc", CreateProfileInput{
		OperationID: "op-reject", ExpectedLimitVersion: 1, OwnerID: "node-a", Protocol: "awg",
		ProfileJSON: json.RawMessage(`{"name":"z"}`), Now: now,
	})
	if !errors.Is(err, ErrProfileRejected) || result.Status != "released" {
		t.Fatalf("rejected create: %+v err=%v", result, err)
	}
}

func TestRequestsOwnershipContextAndAdminDecisions(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	counter := &fakeCounter{counts: map[string]int64{"acc": 1}}
	creator := &fakeCreator{result: ProfileCreateResult{Status: "applied"}}
	service, store, _ := newSelfService(t, counter, creator)
	service.SetBalanceReader(fakeBalance{balance: -500})
	if _, err := store.EnsureLimit(ctx, "acc", []string{RoleStandard}, "admin", now); err != nil {
		t.Fatal(err)
	}
	req, created, err := service.CreateRequest(ctx, "acc", CreateRequestInput{
		OperationID: "req-op-1", RequestedProfileJSON: json.RawMessage(`{"name":"phone","protocol":"awg","owner_id":"node-a"}`),
		Reason: "new device", Device: "iPhone", Now: now,
	})
	if err != nil || !created || req.Status != "pending" || req.BalanceSnapshotMinor == nil || *req.BalanceSnapshotMinor != -500 || req.LimitSnapshotJSON == "" {
		t.Fatalf("create request: %+v created=%v err=%v", req, created, err)
	}
	// Own request only.
	if _, err := service.OwnRequest(ctx, "acc", req.RequestID); err != nil {
		t.Fatal(err)
	}
	if _, err := service.OwnRequest(ctx, "other", req.RequestID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected hidden foreign request, got %v", err)
	}
	own, err := service.OwnRequests(ctx, "acc", "pending", 0, 10)
	if err != nil || len(own) != 1 {
		t.Fatalf("own requests: %+v err=%v", own, err)
	}
	if _, _, err := service.CreateRequest(ctx, "acc", CreateRequestInput{
		OperationID: "req-op-secret", RequestedProfileJSON: json.RawMessage(`{"password":"x"}`), Reason: "x", Now: now,
	}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("secret request must be invalid, got %v", err)
	}

	// Admin limit update with optimistic version and audit.
	if _, err := service.AdminUpdateLimit(ctx, "acc", "op-limit-1", "admin-1", 99, 10, false, "increase", now); !errors.Is(err, ErrVersionConflict) {
		t.Fatalf("expected limit version conflict, got %v", err)
	}
	updated, err := service.AdminUpdateLimit(ctx, "acc", "op-limit-2", "admin-1", 1, 10, false, "increase", now)
	if err != nil || updated.Limit != 10 || updated.Version != 2 || updated.Available != 9 {
		t.Fatalf("update limit: %+v err=%v", updated, err)
	}
	events, err := store.AuditEvents(ctx, "acc")
	if err != nil || len(events) != 1 || events[0].Action != "limit.update" || events[0].ActorID != "admin-1" {
		t.Fatalf("audit after limit update: %+v err=%v", events, err)
	}

	// Decide request one_time; invalid expected version conflicts.
	if _, _, err := service.AdminDecideRequest(ctx, req.RequestID, DecideRequest{
		Decision: "one_time", Reason: "ok", DecidedBy: "admin-1", OperationID: "op-dec-0", ExpectedVersion: 0, Now: now,
	}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("expected invalid expected_version, got %v", err)
	}
	decided, grant, err := service.AdminDecideRequest(ctx, req.RequestID, DecideRequest{
		Decision: "one_time", Reason: "approved once", DecidedBy: "admin-1",
		OperationID: "op-dec-1", ExpectedVersion: 1, Now: now,
	})
	if err != nil || decided.Status != "approved" || grant == nil || decided.Version != 2 {
		t.Fatalf("decide one_time: %+v grant=%v err=%v", decided, grant, err)
	}
	events, err = store.AuditEvents(ctx, req.RequestID)
	if err != nil || len(events) != 1 || events[0].Action != "request.decide" {
		t.Fatalf("audit after decision: %+v err=%v", events, err)
	}
	// Repeating same decision is idempotent; different decision conflicts.
	again, grant2, err := service.AdminDecideRequest(ctx, req.RequestID, DecideRequest{
		Decision: "one_time", Reason: "approved once", DecidedBy: "admin-1",
		OperationID: "op-dec-1-repeat", ExpectedVersion: 1, Now: now,
	})
	if err != nil || grant2 == nil || grant2.GrantID != grant.GrantID || again.Status != "approved" {
		t.Fatalf("repeat decision: %+v grant=%v err=%v", again, grant2, err)
	}
	if _, _, err := service.AdminDecideRequest(ctx, req.RequestID, DecideRequest{
		Decision: "reject", Reason: "changed", DecidedBy: "admin-1",
		OperationID: "op-dec-2", ExpectedVersion: 1, Now: now,
	}); !errors.Is(err, ErrRequestDecided) {
		t.Fatalf("expected request decided, got %v", err)
	}
	// Admin list includes context snapshots.
	all, err := service.AdminRequests(ctx, "", 0, 10)
	if err != nil || len(all) != 1 || all[0].LimitSnapshotJSON == "" {
		t.Fatalf("admin requests: %+v err=%v", all, err)
	}
}
