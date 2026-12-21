package selfservice

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"sync"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

func openTestStore(t *testing.T) (*Store, *sql.DB) {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "selfservice.db"))
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { db.Close() })
	store, err := Open(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	return store, db
}

func TestLimitPolicyRoles(t *testing.T) {
	cases := []struct {
		roles     []string
		limit     int64
		unlimited bool
	}{
		{nil, 0, false},
		{[]string{"unknown"}, 0, false},
		{[]string{RoleTest}, 1, false},
		{[]string{RoleStandard}, 6, false},
		{[]string{RolePremium}, 20, false},
		{[]string{RoleStandard, RolePremium}, 20, false},
		{[]string{RoleStandard, RoleTest}, 6, false},
		{[]string{RoleExclusive}, 0, true},
		{[]string{RoleAdmin}, 0, true},
		{[]string{RoleStandard, RoleExclusive}, 0, true},
		{[]string{" Premium ", "STANDARD"}, 20, false},
	}
	for _, tc := range cases {
		limit, unlimited := LimitForRoles(tc.roles)
		if limit != tc.limit || unlimited != tc.unlimited {
			t.Fatalf("roles %v: got (%d,%v) want (%d,%v)", tc.roles, limit, unlimited, tc.limit, tc.unlimited)
		}
	}
}

func TestEnsureLimitDefaultsAndVersioning(t *testing.T) {
	ctx := context.Background()
	store, db := openTestStore(t)
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	limit, err := store.EnsureLimit(ctx, "acc-std", []string{RoleStandard}, "admin", now)
	if err != nil || limit.LimitCount != 6 || limit.Unlimited || limit.Version != 1 {
		t.Fatalf("ensure standard: %+v err=%v", limit, err)
	}
	// Repeated EnsureLimit is idempotent and does not lower an overridden limit.
	if _, err := store.UpdateLimit(ctx, UpdateLimitRequest{AccountID: "acc-std", LimitCount: 8, ExpectedVersion: 1, Actor: "admin", Reason: "exception", Now: now}); err != nil {
		t.Fatal(err)
	}
	again, err := store.EnsureLimit(ctx, "acc-std", []string{RoleStandard}, "admin", now)
	if err != nil || again.LimitCount != 8 || again.Version != 2 {
		t.Fatalf("ensure existing changed limit: %+v err=%v", again, err)
	}
	ex, err := store.EnsureLimit(ctx, "acc-ex", []string{RoleExclusive, RoleStandard}, "admin", now)
	if err != nil || !ex.Unlimited || ex.LimitCount != 0 {
		t.Fatalf("ensure exclusive: %+v err=%v", ex, err)
	}
	if _, err := store.GetLimit(ctx, "missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected not found, got %v", err)
	}
	// Version conflict.
	if _, err := store.UpdateLimit(ctx, UpdateLimitRequest{AccountID: "acc-std", LimitCount: 5, ExpectedVersion: 1, Actor: "admin", Reason: "stale", Now: now}); !errors.Is(err, ErrVersionConflict) {
		t.Fatalf("expected version conflict, got %v", err)
	}
	// Reopen schema idempotently and verify persisted limit.
	if _, err := Open(ctx, db); err != nil {
		t.Fatal(err)
	}
	got, err := store.GetLimit(ctx, "acc-std")
	if err != nil || got.LimitCount != 8 || got.Version != 2 || got.UpdatedBy != "admin" {
		t.Fatalf("persisted limit: %+v err=%v", got, err)
	}
}

func TestConcurrentReservationsRespectLimitAndIdempotency(t *testing.T) {
	ctx := context.Background()
	store, _ := openTestStore(t)
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	if _, err := store.EnsureLimit(ctx, "acc", []string{RoleStandard}, "admin", now); err != nil {
		t.Fatal(err)
	}
	const workers = 12
	var wg sync.WaitGroup
	var mu sync.Mutex
	success, exceeded := 0, 0
	var succeeded []string
	errs := make(chan error, workers)
	for i := range workers {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			opID := "op-" + string(rune('a'+i))
			_, _, err := store.Reserve(ctx, ReserveRequest{
				AccountID: "acc", OperationID: opID,
				ActiveProfiles: 0, TTL: time.Hour, Now: now,
			})
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				success++
				succeeded = append(succeeded, opID)
			case errors.Is(err, ErrLimitExceeded):
				exceeded++
			default:
				errs <- err
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
	if success != 6 || exceeded != workers-6 {
		t.Fatalf("success=%d exceeded=%d want 6/%d", success, exceeded, workers-6)
	}
	if len(succeeded) != 6 {
		t.Fatalf("succeeded list=%d", len(succeeded))
	}
	firstOp := succeeded[0]
	secondOp := succeeded[1]

	// Repeating the same OperationID/payload returns the existing reservation.
	first, created, err := store.Reserve(ctx, ReserveRequest{
		AccountID: "acc", OperationID: firstOp, ActiveProfiles: 0, TTL: time.Hour, Now: now,
	})
	if err != nil || created || first.State != "reserved" {
		t.Fatalf("repeat reserve: %+v created=%v err=%v", first, created, err)
	}
	// Different payload with same operation ID conflicts.
	if _, _, err := store.Reserve(ctx, ReserveRequest{
		AccountID: "acc", OperationID: firstOp, RequestID: "other", ActiveProfiles: 0, TTL: time.Hour, Now: now,
	}); !errors.Is(err, ErrOperationConflict) {
		t.Fatalf("expected operation conflict, got %v", err)
	}
	// Commit is idempotent; release/commit on finalized reservation conflicts.
	committed, err := store.CommitReservation(ctx, firstOp, now.Add(time.Minute))
	if err != nil || committed.State != "committed" {
		t.Fatalf("commit: %+v err=%v", committed, err)
	}
	if again, err := store.CommitReservation(ctx, firstOp, now.Add(2*time.Minute)); err != nil || again.State != "committed" {
		t.Fatalf("commit repeat: %+v err=%v", again, err)
	}
	if _, err := store.ReleaseReservation(ctx, firstOp, "reject", now); !errors.Is(err, ErrReservationClosed) {
		t.Fatalf("expected closed reservation, got %v", err)
	}
	// One committed profile is now active externally (ActiveProfiles=1); five
	// reservations remain, so a new reservation still exceeds the limit.
	if _, _, err := store.Reserve(ctx, ReserveRequest{
		AccountID: "acc", OperationID: "op-new-1", ActiveProfiles: 1, TTL: time.Hour, Now: now,
	}); !errors.Is(err, ErrLimitExceeded) {
		t.Fatalf("expected limit exceeded with active profile, got %v", err)
	}
	// Release one reserved place, freeing exactly one slot.
	if _, err := store.ReleaseReservation(ctx, secondOp, "rejected", now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if _, created, err := store.Reserve(ctx, ReserveRequest{
		AccountID: "acc", OperationID: "op-new", ActiveProfiles: 1, TTL: time.Hour, Now: now,
	}); err != nil || !created {
		t.Fatalf("reserve after release: created=%v err=%v", created, err)
	}
}

func TestLimitReductionPreservesActiveProfilesAndReleasesExcessReservations(t *testing.T) {
	ctx := context.Background()
	store, _ := openTestStore(t)
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	if _, err := store.EnsureLimit(ctx, "acc", []string{RoleStandard}, "admin", now); err != nil {
		t.Fatal(err)
	}
	for _, op := range []string{"op-1", "op-2", "op-3"} {
		if _, _, err := store.Reserve(ctx, ReserveRequest{AccountID: "acc", OperationID: op, ActiveProfiles: 1, TTL: time.Hour, Now: now}); err != nil {
			t.Fatal(err)
		}
	}
	// Lower limit to 2 with 1 active profile: only one reserved place fits; the
	// newest reservations are released, active profiles are not deleted.
	limit, err := store.UpdateLimit(ctx, UpdateLimitRequest{AccountID: "acc", LimitCount: 2, ExpectedVersion: 1, ActiveProfiles: 1, Actor: "admin", Reason: "reduce", Now: now})
	if err != nil || limit.LimitCount != 2 || limit.Version != 2 {
		t.Fatalf("reduce limit: %+v err=%v", limit, err)
	}
	var released, reserved int
	rows, err := store.db.QueryContext(ctx, `SELECT state FROM limit_reservations WHERE account_id=?`, "acc")
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var st string
		if err := rows.Scan(&st); err != nil {
			t.Fatal(err)
		}
		switch st {
		case "released":
			released++
		case "reserved":
			reserved++
		}
	}
	rows.Close()
	if released != 2 || reserved != 1 {
		t.Fatalf("released=%d reserved=%d want 2/1", released, reserved)
	}
	// New reservation exceeds the reduced available capacity (limit 2 - active 1 - reserved 1 = 0).
	if _, _, err := store.Reserve(ctx, ReserveRequest{AccountID: "acc", OperationID: "op-4", ActiveProfiles: 1, TTL: time.Hour, Now: now}); !errors.Is(err, ErrLimitExceeded) {
		t.Fatalf("expected limit exceeded, got %v", err)
	}
}

func TestRequestGrantExpiryAndSingleUse(t *testing.T) {
	ctx := context.Background()
	store, _ := openTestStore(t)
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	if _, err := store.EnsureLimit(ctx, "acc", []string{RoleStandard}, "admin", now); err != nil {
		t.Fatal(err)
	}
	req, created, err := store.CreateRequest(ctx, ProfileRequest{
		AccountID: "acc", OperationID: "req-op-1", RequestedProfileJSON: `{"name":"phone","protocol":"awg"}`,
		Reason: "new device", Now: now,
	})
	if err != nil || !created || req.Status != "pending" {
		t.Fatalf("create request: %+v created=%v err=%v", req, created, err)
	}
	// Idempotent create.
	again, created, err := store.CreateRequest(ctx, ProfileRequest{
		AccountID: "acc", OperationID: "req-op-1", RequestedProfileJSON: `{"name":"phone","protocol":"awg"}`,
		Reason: "new device", Now: now.Add(time.Minute),
	})
	if err != nil || created || again.RequestID != req.RequestID {
		t.Fatalf("repeat create: %+v created=%v err=%v", again, created, err)
	}
	// Different payload under the same OperationID conflicts.
	if _, _, err := store.CreateRequest(ctx, ProfileRequest{
		AccountID: "acc", OperationID: "req-op-1", RequestedProfileJSON: `{"name":"laptop"}`,
		Reason: "new device", Now: now,
	}); !errors.Is(err, ErrOperationConflict) {
		t.Fatalf("expected operation conflict, got %v", err)
	}
	decided, grant, err := store.DecideRequest(ctx, req.RequestID, DecideRequest{
		Decision: "one_time", Reason: "approved once", DecidedBy: "admin", Now: now,
	})
	if err != nil || decided.Status != "approved" || grant == nil {
		t.Fatalf("decide one_time: %+v grant=%v err=%v", decided, grant, err)
	}
	expires, err := time.Parse(time.RFC3339, grant.ExpiresAt)
	if err != nil || expires.Sub(now) != GrantTTL {
		t.Fatalf("grant expiry=%v want %v", expires, now.Add(GrantTTL))
	}
	// Repeat decision is idempotent and returns the same grant.
	_, grant2, err := store.DecideRequest(ctx, req.RequestID, DecideRequest{Decision: "one_time", Reason: "approved once", DecidedBy: "admin", Now: now.Add(time.Minute)})
	if err != nil || grant2 == nil || grant2.GrantID != grant.GrantID {
		t.Fatalf("repeat decision: grant=%v err=%v", grant2, err)
	}
	// Different decision conflicts.
	if _, _, err := store.DecideRequest(ctx, req.RequestID, DecideRequest{Decision: "reject", Reason: "changed", DecidedBy: "admin", Now: now}); !errors.Is(err, ErrRequestDecided) {
		t.Fatalf("expected request decided conflict, got %v", err)
	}
	// Expired grant cannot be used.
	if _, _, err := store.ConsumeGrant(ctx, grant.GrantID, "create-op-1", now.Add(GrantTTL+time.Second)); !errors.Is(err, ErrGrantExpired) {
		t.Fatalf("expected expired grant, got %v", err)
	}
	// First consumption succeeds, repeating same operation is idempotent,
	// another operation cannot reuse the grant.
	used, consumed, err := store.ConsumeGrant(ctx, grant.GrantID, "create-op-1", now.Add(time.Hour))
	if err != nil || !consumed || used.UsedOperationID != "create-op-1" {
		t.Fatalf("consume: %+v consumed=%v err=%v", used, consumed, err)
	}
	usedAgain, consumed, err := store.ConsumeGrant(ctx, grant.GrantID, "create-op-1", now.Add(2*time.Hour))
	if err != nil || consumed || usedAgain.UsedOperationID != "create-op-1" {
		t.Fatalf("consume repeat: %+v consumed=%v err=%v", usedAgain, consumed, err)
	}
	if _, _, err := store.ConsumeGrant(ctx, grant.GrantID, "create-op-2", now.Add(3*time.Hour)); !errors.Is(err, ErrGrantUsed) {
		t.Fatalf("expected grant used, got %v", err)
	}
	if got, err := store.GetRequest(ctx, req.RequestID); err != nil || got.Status != "applied" {
		t.Fatalf("request status after use: %+v err=%v", got, err)
	}
	// Reject and increase_limit decisions.
	reqReject, _, err := store.CreateRequest(ctx, ProfileRequest{AccountID: "acc", OperationID: "req-op-2", RequestedProfileJSON: `{}`, Reason: "x", Now: now})
	if err != nil {
		t.Fatal(err)
	}
	rejected, g, err := store.DecideRequest(ctx, reqReject.RequestID, DecideRequest{Decision: "reject", Reason: "no", DecidedBy: "admin", Now: now})
	if err != nil || rejected.Status != "rejected" || g != nil {
		t.Fatalf("reject: %+v grant=%v err=%v", rejected, g, err)
	}
	reqInc, _, err := store.CreateRequest(ctx, ProfileRequest{AccountID: "acc", OperationID: "req-op-3", RequestedProfileJSON: `{}`, Reason: "more", Now: now})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.DecideRequest(ctx, reqInc.RequestID, DecideRequest{Decision: "increase_limit", NewLimit: 10, Reason: "ok", DecidedBy: "admin", Now: now}); err != nil {
		t.Fatal(err)
	}
	limit, err := store.GetLimit(ctx, "acc")
	if err != nil || limit.LimitCount != 10 || limit.Version != 2 {
		t.Fatalf("limit after increase: %+v err=%v", limit, err)
	}
}
