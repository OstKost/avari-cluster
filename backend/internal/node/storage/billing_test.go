package storage

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func openBillingStore(t *testing.T) (*Store, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "node.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s, path
}

func TestBillingMigrationRestartAndDefaults(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "node.db")
	now := time.Unix(1_700_000_000, 0).UTC()
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	var version int
	if err := s.db.QueryRow("PRAGMA user_version").Scan(&version); err != nil || version != 10 {
		t.Fatalf("schema version=%d err=%v", version, err)
	}
	st, err := s.BillingSelfStatus(ctx, "node-a", "user-1", now)
	if err != nil {
		t.Fatal(err)
	}
	if st.Status != BillingStatusDue || !st.IsDue || st.Currency != DefaultBillingCurrency ||
		st.RecommendedAmountKopecks != DefaultBillingAmountKopecks || st.PeriodDays != DefaultBillingPeriodDays ||
		st.History == nil || len(st.History) != 0 || st.DaysRemaining != 0 || st.Requisites.SBPPhone != "" {
		t.Fatalf("unexpected default status: %+v", st)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	st2, err := reopened.BillingSelfStatus(ctx, "node-a", "user-1", now)
	if err != nil || st2.Status != BillingStatusDue {
		t.Fatalf("status after restart: %+v %v", st2, err)
	}
}

func TestBillingSubmitConfirmIdempotencyAndPeriod(t *testing.T) {
	ctx := context.Background()
	s, _ := openBillingStore(t)
	now := time.Unix(1_700_000_000, 0).UTC()
	payment, created, err := s.BillingSubmitPayment(ctx, "node-a", "user-1", "op-pay-1", 20000, "  перевод по СБП  ", now)
	if err != nil || !created {
		t.Fatalf("submit: created=%v err=%v", created, err)
	}
	if payment.Status != BillingPaymentPending || payment.AmountKopecks != 20000 || payment.Currency != "RUB" ||
		payment.PeriodDays != 30 || payment.Note != "перевод по СБП" || payment.OwnerID != "node-a" || payment.Source != BillingSourceUser {
		t.Fatalf("payment: %+v", payment)
	}
	// Replay with the same operation ID returns the same record without a duplicate.
	replay, created, err := s.BillingSubmitPayment(ctx, "node-a", "user-1", "op-pay-1", 20000, "перевод по СБП", now.Add(time.Hour))
	if err != nil || created || replay.ID != payment.ID {
		t.Fatalf("replay: created=%v id=%d err=%v", created, replay.ID, err)
	}
	// Same operation ID with a different input is a conflict and does not change state.
	if _, _, err := s.BillingSubmitPayment(ctx, "node-a", "user-1", "op-pay-1", 30000, "другое", now); !errors.Is(err, ErrBillingConflict) {
		t.Fatalf("conflict: %v", err)
	}
	// A second pending payment for the same actor is rejected.
	if _, _, err := s.BillingSubmitPayment(ctx, "node-a", "user-1", "op-pay-2", 20000, "", now); !errors.Is(err, ErrBillingPending) {
		t.Fatalf("second pending: %v", err)
	}
	// Status shows pending and hides due while the request is on review.
	st, err := s.BillingSelfStatus(ctx, "node-a", "user-1", now)
	if err != nil || st.Status != BillingStatusPending || st.IsDue || len(st.History) != 1 {
		t.Fatalf("pending status: %+v %v", st, err)
	}
	// Concurrent identical confirmations produce one transition and one replay.
	var wg sync.WaitGroup
	type result struct {
		p       BillingPayment
		created bool
		err     error
	}
	results := make(chan result, 2)
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			p, created, err := s.BillingReviewPayment(ctx, "node-a", "admin-1", payment.ID, "op-review-1", "confirm", "", now.Add(time.Minute))
			results <- result{p, created, err}
		}()
	}
	wg.Wait()
	close(results)
	firstCount := 0
	for r := range results {
		if r.err != nil {
			t.Fatal(r.err)
		}
		if r.created {
			firstCount++
		}
		if r.p.Status != BillingPaymentConfirmed || r.p.ReviewedBy != "admin-1" || r.p.PeriodStart == nil || r.p.PeriodEnd == nil {
			t.Fatalf("confirmed payment: %+v", r.p)
		}
	}
	if firstCount != 1 {
		t.Fatalf("expected one confirmation transition, got %d", firstCount)
	}
	// A different operation ID cannot re-confirm an already reviewed payment.
	if _, _, err := s.BillingReviewPayment(ctx, "node-a", "admin-1", payment.ID, "op-review-2", "confirm", "", now); !errors.Is(err, ErrBillingNotPending) {
		t.Fatalf("second review: %v", err)
	}
	if _, _, err := s.BillingReviewPayment(ctx, "node-a", "admin-1", payment.ID, "op-review-3", "reject", "нет", now); !errors.Is(err, ErrBillingNotPending) {
		t.Fatalf("reject after confirm: %v", err)
	}
	// Period starts at confirmation time and lasts period_days.
	st, err = s.BillingSelfStatus(ctx, "node-a", "user-1", now.Add(time.Minute))
	if err != nil || st.Status != BillingStatusPaid || st.IsDue || st.DaysRemaining != 30 || st.LastPaidAt == nil {
		t.Fatalf("paid status: %+v %v", st, err)
	}
	if !st.NextDueAt.Equal(now.Add(time.Minute).Add(30 * 24 * time.Hour)) {
		t.Fatalf("next due: %s", st.NextDueAt)
	}
	// A later confirmation extends from the existing paid_until.
	p2, _, err := s.BillingSubmitPayment(ctx, "node-a", "user-1", "op-pay-3", 20000, "", now.Add(2*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	p2, _, err = s.BillingReviewPayment(ctx, "node-a", "admin-1", p2.ID, "op-review-4", "confirm", "", now.Add(2*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if p2.PeriodStart == nil || !p2.PeriodStart.Equal(st.NextDueAt) || !p2.PeriodEnd.Equal(st.NextDueAt.Add(30*24*time.Hour)) {
		t.Fatalf("prepay period: %+v", p2)
	}
}

func TestBillingRejectRequiresReasonAndKeepsState(t *testing.T) {
	ctx := context.Background()
	s, _ := openBillingStore(t)
	now := time.Unix(1_700_000_000, 0).UTC()
	p, _, err := s.BillingSubmitPayment(ctx, "node-a", "user-1", "op-pay", 15000, "заметка <script>alert(1)</script>", now)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.BillingReviewPayment(ctx, "node-a", "admin-1", p.ID, "op-rej-empty", "reject", "  ", now); !errors.Is(err, ErrBillingInvalid) {
		t.Fatalf("empty reason: %v", err)
	}
	if _, _, err := s.BillingReviewPayment(ctx, "node-a", "admin-1", p.ID, "op-confirm-reason", "confirm", "cause", now); !errors.Is(err, ErrBillingInvalid) {
		t.Fatalf("confirm reason: %v", err)
	}
	rejected, created, err := s.BillingReviewPayment(ctx, "node-a", "admin-1", p.ID, "op-rej", "reject", "Не найден перевод", now)
	if err != nil || !created || rejected.Status != BillingPaymentRejected || rejected.RejectionReason != "Не найден перевод" || rejected.ReviewedAt == nil || rejected.PeriodStart != nil {
		t.Fatalf("reject: %+v created=%v err=%v", rejected, created, err)
	}
	st, err := s.BillingSelfStatus(ctx, "node-a", "user-1", now)
	if err != nil || st.Status != BillingStatusDue || !st.IsDue || len(st.History) != 1 || st.History[0].RejectionReason != "Не найден перевод" {
		t.Fatalf("status after reject: %+v %v", st, err)
	}
	// After rejection the user can submit a new payment.
	if _, _, err := s.BillingSubmitPayment(ctx, "node-a", "user-1", "op-pay-2", 20000, "", now.Add(time.Minute)); err != nil {
		t.Fatalf("resubmit: %v", err)
	}
}

func TestBillingValidationBounds(t *testing.T) {
	ctx := context.Background()
	s, _ := openBillingStore(t)
	now := time.Unix(1_700_000_000, 0).UTC()
	cases := []struct {
		name   string
		amount int64
		note   string
	}{
		{"zero", 0, ""},
		{"negative", -100, ""},
		{"too large", MaxBillingAmountKopecks + 1, ""},
		{"zero op", 100, ""},
		{"long note", 100, strings.Repeat("a", MaxBillingNoteRunes+1)},
		{"nul note", 100, "bad\x00note"},
	}
	for i, tc := range cases {
		opID := "op-bound-" + string(rune('a'+i))
		if tc.name == "zero op" {
			opID = ""
		}
		if _, _, err := s.BillingSubmitPayment(ctx, "node-a", "user-1", opID, tc.amount, tc.note, now); !errors.Is(err, ErrBillingInvalid) {
			t.Fatalf("%s: %v", tc.name, err)
		}
	}
	if _, _, err := s.BillingSubmitPayment(ctx, "node-a", "bad actor!", "op", 100, "", now); !errors.Is(err, ErrBillingInvalid) {
		t.Fatalf("invalid actor: %v", err)
	}
	if _, err := s.BillingPaymentByID(ctx, 999); !errors.Is(err, ErrBillingNotFound) {
		t.Fatalf("missing payment: %v", err)
	}
	if _, err := s.BillingPaymentByID(ctx, 0); !errors.Is(err, ErrBillingInvalid) {
		t.Fatalf("invalid id: %v", err)
	}
}

func TestBillingManualPaymentSettingsSnoozeAndAudit(t *testing.T) {
	ctx := context.Background()
	s, _ := openBillingStore(t)
	now := time.Unix(1_700_000_000, 0).UTC()
	settings, created, err := s.BillingUpdateSettings(ctx, "node-a", "admin-1", "op-settings", BillingSettingsUpdate{
		Currency: "RUB", RecommendedAmountKopecks: 25000, PeriodDays: 30,
		SBPPhone: "+7 (900) 000-00-00", SBPBank: "Т-Банк", PaymentNote: "Переведите сумму и отправьте чек",
	}, now)
	if err != nil || !created || settings.RecommendedAmountKopecks != 25000 || settings.Requisites.SBPPhone == "" || settings.UpdatedBy != "admin-1" {
		t.Fatalf("settings: %+v created=%v err=%v", settings, created, err)
	}
	// Replay settings is idempotent; a different payload conflicts.
	replayed, created, err := s.BillingUpdateSettings(ctx, "node-a", "admin-1", "op-settings", BillingSettingsUpdate{
		Currency: "RUB", RecommendedAmountKopecks: 25000, PeriodDays: 30,
		SBPPhone: "+7 (900) 000-00-00", SBPBank: "Т-Банк", PaymentNote: "Переведите сумму и отправьте чек",
	}, now.Add(time.Hour))
	if err != nil || created || replayed.RecommendedAmountKopecks != 25000 {
		t.Fatalf("settings replay: %+v created=%v err=%v", replayed, created, err)
	}
	if _, _, err := s.BillingUpdateSettings(ctx, "node-a", "admin-1", "op-settings", BillingSettingsUpdate{
		Currency: "RUB", RecommendedAmountKopecks: 999, PeriodDays: 30,
	}, now); !errors.Is(err, ErrBillingConflict) {
		t.Fatalf("settings conflict: %v", err)
	}
	if _, _, err := s.BillingUpdateSettings(ctx, "node-a", "admin-1", "op-bad-settings", BillingSettingsUpdate{
		Currency: "rub", RecommendedAmountKopecks: 25000, PeriodDays: 30,
	}, now); !errors.Is(err, ErrBillingInvalid) {
		t.Fatalf("bad currency: %v", err)
	}
	manual, created, err := s.BillingRecordManualPayment(ctx, "node-a", "admin-1", "op-manual", "user-2", 30000, "наличные", 60, now)
	if err != nil || !created || manual.Status != BillingPaymentConfirmed || manual.Source != BillingSourceAdmin ||
		manual.SubmittedBy != "admin-1" || manual.PeriodDays != 60 || manual.ReviewedBy != "admin-1" || manual.PeriodStart == nil || manual.PeriodEnd == nil {
		t.Fatalf("manual: %+v created=%v err=%v", manual, created, err)
	}
	replayManual, created, err := s.BillingRecordManualPayment(ctx, "node-a", "admin-1", "op-manual", "user-2", 30000, "наличные", 60, now.Add(time.Hour))
	if err != nil || created || replayManual.ID != manual.ID {
		t.Fatalf("manual replay: %+v created=%v err=%v", replayManual, created, err)
	}
	st, err := s.BillingSelfStatus(ctx, "node-a", "user-2", now)
	if err != nil || st.Status != BillingStatusPaid || st.DaysRemaining != 60 {
		t.Fatalf("manual user status: %+v %v", st, err)
	}
	// Snooze makes a due user snoozed until the requested day count.
	snoozed, created, err := s.BillingSnooze(ctx, "node-a", "user-1", "op-snooze", 3, now)
	if err != nil || !created || snoozed.Status != BillingStatusSnoozed || snoozed.SnoozedUntil == nil || !snoozed.SnoozedUntil.Equal(now.Add(3*24*time.Hour)) {
		t.Fatalf("snooze: %+v created=%v err=%v", snoozed, created, err)
	}
	replaySnooze, created, err := s.BillingSnooze(ctx, "node-a", "user-1", "op-snooze", 3, now.Add(time.Hour))
	if err != nil || created || replaySnooze.Status != BillingStatusSnoozed {
		t.Fatalf("snooze replay: %+v created=%v err=%v", replaySnooze, created, err)
	}
	if _, _, err := s.BillingSnooze(ctx, "node-a", "user-1", "op-snooze-bad", 0, now); !errors.Is(err, ErrBillingInvalid) {
		t.Fatalf("bad snooze: %v", err)
	}
	overview, err := s.BillingAdminOverview(ctx, "node-a", now)
	if err != nil {
		t.Fatal(err)
	}
	if overview.OwnerID != "node-a" || overview.Summary.ConfirmedCount != 1 || overview.Summary.PendingCount != 0 ||
		overview.Summary.TotalPayments != 1 || overview.Summary.CollectedKopecks != 30000 || len(overview.Payments) != 1 ||
		overview.Settings.RecommendedAmountKopecks != 25000 || overview.Topups == nil || overview.Summary.Breakdown == nil {
		t.Fatalf("overview: %+v", overview)
	}
	audit, err := s.BillingAudit(ctx, 0, 100)
	if err != nil || len(audit) < 3 {
		t.Fatalf("audit: %+v %v", audit, err)
	}
	actions := map[string]bool{}
	for _, e := range audit {
		actions[e.Action] = true
		if e.Outcome != "Allowed" || e.At.IsZero() {
			t.Fatalf("audit entry: %+v", e)
		}
	}
	for _, want := range []string{"settings_updated", "payment_recorded_admin", "reminder_snoozed"} {
		if !actions[want] {
			t.Fatalf("missing audit action %s in %+v", want, actions)
		}
	}
}

func TestBillingStoreRejectsOwnerMismatch(t *testing.T) {
	ctx := context.Background()
	s, _ := openBillingStore(t)
	now := time.Unix(1_700_000_000, 0).UTC()
	if _, err := s.BillingSelfStatus(ctx, "node-a", "user-1", now); err != nil {
		t.Fatal(err)
	}
	if _, err := s.BillingSelfStatus(ctx, "node-b", "user-1", now); !errors.Is(err, ErrBillingInvalid) {
		t.Fatalf("owner mismatch accepted: %v", err)
	}
}
