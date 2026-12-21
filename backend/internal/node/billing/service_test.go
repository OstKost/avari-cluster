package billing

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

type fakePeriodSource struct {
	inputs PeriodInputs
	err    error
}

func (f *fakePeriodSource) BillingInputs(context.Context, string) (PeriodInputs, error) {
	return f.inputs, f.err
}

func newBillingService(t *testing.T) (*Service, *Store, *sql.DB) {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "billing-svc.db"))
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { db.Close() })
	store, err := Open(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	service, err := NewService(store)
	if err != nil {
		t.Fatal(err)
	}
	return service, store, db
}

func TestBillingAdminMutationsIdempotencyAndAudit(t *testing.T) {
	ctx := context.Background()
	service, _, _ := newBillingService(t)
	e := shared("s1", minorYuan(1000))
	first, created, err := service.CreateExpense(ctx, "op-e1", e, "admin-1")
	if err != nil || !created || first.ExpenseID != "s1" || first.Version != 1 || first.AmountTrafficMinor != minorYuan(1000) {
		t.Fatalf("create expense: created=%v expense=%+v err=%v", created, first, err)
	}
	again, created, err := service.CreateExpense(ctx, "op-e1", e, "admin-1")
	if err != nil || created || again != first {
		t.Fatalf("repeat expense: created=%v expense=%+v err=%v", created, again, err)
	}
	changed := e
	changed.Purpose = "different"
	changed.AmountTrafficMinor = 0
	if _, _, err := service.CreateExpense(ctx, "op-e1", changed, "admin-1"); !errors.Is(err, ErrOperationConflict) {
		t.Fatalf("expected operation conflict, got %v", err)
	}
	// Version conflict on update.
	newPurpose := "updated"
	if _, err := service.UpdateExpense(ctx, "op-e2", "s1", 99, ExpensePatch{Purpose: &newPurpose}, "admin-1"); !errors.Is(err, ErrVersionConflict) {
		t.Fatalf("expected version conflict, got %v", err)
	}
	updated, err := service.UpdateExpense(ctx, "op-e3", "s1", 1, ExpensePatch{Purpose: &newPurpose}, "admin-1")
	if err != nil || updated.Version != 2 || updated.Purpose != "updated" {
		t.Fatalf("update expense: %+v err=%v", updated, err)
	}
	// Manual top-up: requires checked payment fields and updates balance idempotently.
	topup := TopUpRequest{AccountID: "acc-1", AmountMinor: 10000, PaidAt: "2026-12-20T10:00:00Z", PaymentMethod: "card", ExternalReference: "ext-123", Note: "verified"}
	entry, created, err := service.RegisterTopUp(ctx, "op-t1", "admin-1", topup)
	if err != nil || !created || entry.AmountMinor != 10000 {
		t.Fatalf("topup: %+v created=%v err=%v", entry, created, err)
	}
	entry2, created, err := service.RegisterTopUp(ctx, "op-t1", "admin-1", topup)
	if err != nil || created || entry2.EntryID != entry.EntryID {
		t.Fatalf("repeat topup: %+v created=%v err=%v", entry2, created, err)
	}
	topup.AmountMinor = 20000
	if _, _, err := service.RegisterTopUp(ctx, "op-t1", "admin-1", topup); !errors.Is(err, ErrOperationConflict) {
		t.Fatalf("expected topup conflict, got %v", err)
	}
	if _, _, err := service.RegisterTopUp(ctx, "op-t2", "admin-1", TopUpRequest{AccountID: "acc-1", AmountMinor: 100}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("missing payment evidence must be invalid, got %v", err)
	}
	adjust, created, err := service.RegisterAdjustment(ctx, "op-a1", "admin-1", AdjustmentRequest{AccountID: "acc-1", PeriodID: "2026-12", AmountMinor: -2000, Reason: "correction"})
	if err != nil || !created || adjust.AmountMinor != -2000 {
		t.Fatalf("adjustment: %+v created=%v err=%v", adjust, created, err)
	}
	balance, err := service.Balance(ctx, "acc-1")
	if err != nil || balance.BalanceMinor != 8000 || balance.Version != 2 {
		t.Fatalf("balance: %+v err=%v", balance, err)
	}
	ledger, err := service.Ledger(ctx, "acc-1", "", 0, 10)
	if err != nil || len(ledger) != 2 {
		t.Fatalf("ledger entries=%v err=%v", ledger, err)
	}
	// Audit contains all admin mutations.
	events, err := service.AuditEvents(ctx, "")
	if err != nil || len(events) < 4 {
		t.Fatalf("audit events=%v err=%v", events, err)
	}
}

func TestBillingRecommendationAndExclusiveContour(t *testing.T) {
	ctx := context.Background()
	service, _, db := newBillingService(t)
	// Three closed charges: oldest 1000 minor, middle 2000, latest 3000.
	for period, charge := range map[string]int64{"2026-09": 1000, "2026-10": 2000, "2026-11": 3000} {
		components, inputs := "{}", "{}"
		if period == "2026-09" {
			components = `{"profiles_micros":1,"servers_micros":2,"traffic_micros":3}`
			inputs = `{"n":1}`
		}
		if _, err := db.ExecContext(ctx, `INSERT INTO period_charges(period_id,account_id,charge_minor,components_micros_json,inputs_json,rounding_adjustment_minor)
 VALUES(?,?,?,?,?,0)`, period, "acc-1", charge, components, inputs); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := service.RegisterTopUp(ctx, "op-r1", "admin", TopUpRequest{AccountID: "acc-1", AmountMinor: 4000, PaidAt: "2026-12-01T00:00:00Z", PaymentMethod: "cash", ExternalReference: "x"}); err != nil {
		t.Fatal(err)
	}
	rec, err := service.Recommendation(ctx, "acc-1")
	if err != nil {
		t.Fatal(err)
	}
	// 0.10*1000 + 0.30*2000 + 0.60*3000 = 2500; balance 4000 -> top-up 0.
	if rec.ForecastChargeMinor != 2500 || rec.CurrentBalanceMinor != 4000 || rec.RecommendedTopUpMinor != 0 {
		t.Fatalf("recommendation: %+v", rec)
	}
	// Debt pushes recommendation up by the debt.
	if _, _, err := service.RegisterAdjustment(ctx, "op-r2", "admin", AdjustmentRequest{AccountID: "acc-1", AmountMinor: -30000, Reason: "debt"}); err != nil {
		t.Fatal(err)
	}
	rec, err = service.Recommendation(ctx, "acc-1")
	if err != nil || rec.RecommendedTopUpMinor != 28500 {
		t.Fatalf("recommendation with debt: %+v err=%v", rec, err)
	}
	// Statement returns exact components/inputs from stored charge.
	stmt, err := service.Statement(ctx, "acc-1", "2026-09")
	if err != nil || stmt.ChargeMinor != 1000 || stmt.Components.ProfilesMicros != 1 || stmt.Inputs.N != 1 {
		t.Fatalf("statement: %+v err=%v", stmt, err)
	}
	if _, err := service.Statement(ctx, "acc-1", "2026-08"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing statement err=%v", err)
	}
}

func mainExamplePayers() []Payer {
	return payers(
		struct {
			id   string
			p, t int64
		}{"A", 4, 100},
		struct {
			id   string
			p, t int64
		}{"B", 2, 50},
		struct {
			id   string
			p, t int64
		}{"C", 6, 200},
		struct {
			id   string
			p, t int64
		}{"D", 1, 0},
		struct {
			id   string
			p, t int64
		}{"E", 3, 150},
	)
}

func TestClosePeriodIdempotencyCompletenessAndFund(t *testing.T) {
	ctx := context.Background()
	service, _, db := newBillingService(t)
	src := &fakePeriodSource{inputs: PeriodInputs{Payers: mainExamplePayers(), Complete: false, SourceVersion: "m19-v1"}}
	service.SetPeriodSource(src)
	for i, amount := range []int64{1000, 1000, 500, 500} {
		id := "s" + string(rune('0'+i))
		if _, _, err := service.CreateExpense(ctx, "op-e"+id, shared(id, minorYuan(amount)), "admin"); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := service.CreateExpense(ctx, "op-ex", Expense{ExpenseID: "ex", Purpose: "exclusive", Contour: ContourExclusive, OriginalAmountMinor: minorYuan(1000), OriginalCurrency: "RUB", FXRateMicros: 1_000_000, AmountTrafficMinor: minorYuan(1000), PeriodStart: "2026-12-01", PeriodEnd: "2026-12-31", Status: ExpenseActive}, "admin"); err != nil {
		t.Fatal(err)
	}
	// Incomplete source blocks preview/close.
	preview, err := service.PreviewPeriod(ctx, "2026-12")
	if err != nil || preview.Complete || preview.BudgetMinor != minorYuan(4500) {
		t.Fatalf("preview incomplete: %+v err=%v", preview, err)
	}
	_, err = service.ClosePeriod(ctx, CloseRequest{PeriodID: "2026-12", OperationID: "op-close-1", ExpectedVersion: 0, ActorID: "admin", Confirm: true})
	if !errors.Is(err, ErrPeriodIncomplete) {
		t.Fatalf("expected period incomplete, got %v", err)
	}
	var periodCount int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM billing_periods`).Scan(&periodCount); err != nil || periodCount != 0 {
		t.Fatalf("incomplete close persisted period: %d %v", periodCount, err)
	}
	// Complete and close.
	src.inputs.Complete = true
	result, err := service.ClosePeriod(ctx, CloseRequest{PeriodID: "2026-12", OperationID: "op-close-1", ExpectedVersion: 0, ActorID: "admin", Confirm: true})
	if err != nil {
		t.Fatal(err)
	}
	if result.BudgetMinor != minorYuan(4500) || result.TotalChargesMinor != result.BudgetMinor || len(result.Charges) != 5 {
		t.Fatalf("close result: %+v", result)
	}
	// Final charges match the canonical example.
	want := map[string]int64{"A": minorYuan(990), "B": minorYuan(660), "C": minorYuan(1420), "D": minorYuan(440), "E": minorYuan(990)}
	for _, c := range result.Charges {
		if c.FinalMinor != want[c.AccountID] {
			t.Fatalf("charge %s=%d want %d", c.AccountID, c.FinalMinor, want[c.AccountID])
		}
	}
	// Negative balances are allowed and ledger charges are negative.
	bal, err := service.Balance(ctx, "A")
	if err != nil || bal.BalanceMinor != -minorYuan(990) {
		t.Fatalf("balance A: %+v err=%v", bal, err)
	}
	ledger, err := service.Ledger(ctx, "A", "2026-12", 0, 10)
	if err != nil || len(ledger) != 1 || ledger[0].Kind != "charge" || ledger[0].AmountMinor != -minorYuan(990) {
		t.Fatalf("ledger A: %+v err=%v", ledger, err)
	}
	// Fund received the reserve surplus; carried balance does not alter budget.
	if result.FundBalanceMinor != minorYuan(1500) {
		t.Fatalf("fund balance=%d want %d", result.FundBalanceMinor, minorYuan(1500))
	}
	// Repeat close with same operation is idempotent and creates no duplicates.
	again, err := service.ClosePeriod(ctx, CloseRequest{PeriodID: "2026-12", OperationID: "op-close-1", ExpectedVersion: 0, ActorID: "admin", Confirm: true})
	if err != nil || again.BudgetMinor != result.BudgetMinor || len(again.Charges) != 5 {
		t.Fatalf("repeat close: %+v err=%v", again, err)
	}
	var ledgerCount int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM ledger_entries WHERE period_id='2026-12'`).Scan(&ledgerCount); err != nil || ledgerCount != 5 {
		t.Fatalf("ledger count=%d err=%v", ledgerCount, err)
	}
	// Different operation or version on closed period conflicts.
	if _, err := service.ClosePeriod(ctx, CloseRequest{PeriodID: "2026-12", OperationID: "op-close-2", ExpectedVersion: 1, ActorID: "admin", Confirm: true}); !errors.Is(err, ErrPeriodClosed) {
		t.Fatalf("expected period closed, got %v", err)
	}
	// Next period uses its own budget regardless of carried fund balance.
	src.inputs.Payers = payers(struct {
		id   string
		p, t int64
	}{"A", 1, 10})
	nextPreview, err := service.PreviewPeriod(ctx, "2027-01")
	if err != nil {
		t.Fatal(err)
	}
	nextExpense := shared("s-next", minorYuan(1000))
	nextExpense.PeriodStart, nextExpense.PeriodEnd = "2027-01-01", "2027-01-31"
	if _, _, err := service.CreateExpense(ctx, "op-e-next", nextExpense, "admin"); err != nil {
		t.Fatal(err)
	}
	nextPreview, err = service.PreviewPeriod(ctx, "2027-01")
	if err != nil {
		t.Fatal(err)
	}
	if nextPreview.BudgetMinor != minorYuan(1500) || nextPreview.FundBalanceMinor != minorYuan(1500) {
		t.Fatalf("next preview: %+v", nextPreview)
	}
}

func TestCloseDebtNoticeThresholdAndNoAutoRestriction(t *testing.T) {
	ctx := context.Background()
	service, _, db := newBillingService(t)
	src := &fakePeriodSource{inputs: PeriodInputs{Payers: payers(
		struct {
			id   string
			p, t int64
		}{"old", 0, 0},
		struct {
			id   string
			p, t int64
		}{"fresh", 0, 0},
	), Complete: true}}
	service.SetPeriodSource(src)
	if _, _, err := service.CreateExpense(ctx, "op-e", shared("s", minorYuan(1000)), "admin"); err != nil {
		t.Fatal(err)
	}
	// old has a negative balance for 31 days; fresh becomes negative only now.
	oldTime := time.Now().UTC().Add(-31 * 24 * time.Hour).Format(time.RFC3339)
	if _, err := db.ExecContext(ctx, `INSERT INTO account_balances(account_id,balance_minor,version,updated_at) VALUES('old',-100,1,?)`, oldTime); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO ledger_entries(entry_id,account_id,kind,amount_minor,currency,operation_id,actor_id,created_at)
 VALUES('e-old','old','adjustment',-100,'TRAFFIC','op-old','admin',?)`, oldTime); err != nil {
		t.Fatal(err)
	}
	result, err := service.ClosePeriod(ctx, CloseRequest{PeriodID: "2026-12", OperationID: "op-close-debt", ExpectedVersion: 0, ActorID: "admin", Confirm: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Notices) != 1 || result.Notices[0].AccountID != "old" {
		t.Fatalf("debt notices: %+v", result.Notices)
	}
	// Manual acknowledgement only; no automatic profile/VPN change is implemented.
	ack, err := service.AcknowledgeDebtNotice(ctx, "op-ack-1", result.Notices[0].NoticeID, "admin")
	if err != nil || ack.Status != "acknowledged" || ack.AcknowledgedBy != "admin" {
		t.Fatalf("ack notice: %+v err=%v", ack, err)
	}
	debts, err := service.Debts(ctx)
	if err != nil || len(debts) != 2 {
		t.Fatalf("debts: %+v err=%v", debts, err)
	}
	// Fund covers N=0 deficit as a carried balance.
	service2, _, _ := newBillingService(t)
	src2 := &fakePeriodSource{inputs: PeriodInputs{Complete: true}}
	service2.SetPeriodSource(src2)
	if _, _, err := service2.CreateExpense(ctx, "op-e2", shared("s", minorYuan(1000)), "admin"); err != nil {
		t.Fatal(err)
	}
	res2, err := service2.ClosePeriod(ctx, CloseRequest{PeriodID: "2026-12", OperationID: "op-close-n0", ExpectedVersion: 0, ActorID: "admin", Confirm: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(res2.Charges) != 0 || res2.FundBalanceMinor != -minorYuan(1500) {
		t.Fatalf("N=0 close result: %+v", res2)
	}
	fund, err := service2.Fund(ctx, "2026-12")
	if err != nil || len(fund.Entries) == 0 || fund.BalanceMinor != -minorYuan(1500) {
		t.Fatalf("fund: %+v err=%v", fund, err)
	}
}
