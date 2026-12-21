package billing

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"

	_ "modernc.org/sqlite"
)

func minorYuan(v int64) int64 { return v * 100 } // ₮ -> 0.01 ₮ minor

func shared(id string, amountMinor int64) Expense {
	return Expense{
		ExpenseID: id, Purpose: id, Contour: ContourShared,
		OriginalAmountMinor: amountMinor, OriginalCurrency: "RUB",
		FXRateMicros: 1_000_000, AmountTrafficMinor: amountMinor,
		PeriodStart: "2026-12-01", PeriodEnd: "2026-12-31",
		Status: ExpenseActive, Version: 1,
	}
}

func payers(rows ...struct {
	id string
	p  int64
	t  int64
}) []Payer {
	out := make([]Payer, 0, len(rows))
	for _, r := range rows {
		out = append(out, Payer{AccountID: r.id, ProfilesMicros: r.p * ProfileScale, TrafficBytes: r.t})
	}
	return out
}

func finalMap(res PeriodResult) map[string]int64 {
	out := make(map[string]int64, len(res.Charges))
	for _, c := range res.Charges {
		out[c.AccountID] = c.FinalMinor
	}
	return out
}

func TestBillingModelExamples(t *testing.T) {
	params := DefaultParams()
	cases := []struct {
		name     string
		expenses []Expense
		payers   []Payer
		budget   int64 // minor
		final    map[string]int64
	}{
		{
			name: "main example",
			expenses: []Expense{
				shared("s1", minorYuan(1000)), shared("s2", minorYuan(1000)),
				shared("s3", minorYuan(500)), shared("s4", minorYuan(500)),
				{ExpenseID: "ex", Contour: ContourExclusive, AmountTrafficMinor: minorYuan(1000), FXRateMicros: 1_000_000, Status: ExpenseActive},
			},
			payers: payers(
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
			),
			budget: minorYuan(4500),
			final: map[string]int64{
				"A": minorYuan(990), "B": minorYuan(660), "C": minorYuan(1420),
				"D": minorYuan(440), "E": minorYuan(990),
			},
		},
		{
			name: "variant A",
			expenses: []Expense{
				shared("s1", minorYuan(1200)), shared("s2", minorYuan(800)), shared("s3", minorYuan(500)),
			},
			payers: payers(
				struct {
					id   string
					p, t int64
				}{"A", 3, 120},
				struct {
					id   string
					p, t int64
				}{"B", 6, 80},
				struct {
					id   string
					p, t int64
				}{"C", 1, 0},
				struct {
					id   string
					p, t int64
				}{"D", 0, 0},
			),
			budget: minorYuan(3750),
			final: map[string]int64{
				"A": minorYuan(1340), "B": minorYuan(1570),
				"C": minorYuan(490), "D": minorYuan(350),
			},
		},
		{
			name: "variant B roles and exclusive",
			expenses: []Expense{
				shared("s1", minorYuan(1000)), shared("s2", minorYuan(2000)),
				{ExpenseID: "ex1", Contour: ContourExclusive, AmountTrafficMinor: minorYuan(1200), FXRateMicros: 1_000_000, Status: ExpenseActive},
				{ExpenseID: "ex2", Contour: ContourExclusive, AmountTrafficMinor: minorYuan(800), FXRateMicros: 1_000_000, Status: ExpenseActive},
			},
			payers: payers(
				struct {
					id   string
					p, t int64
				}{"A", 2, 100},
				struct {
					id   string
					p, t int64
				}{"B", 5, 300},
				struct {
					id   string
					p, t int64
				}{"C", 1, 0},
				struct {
					id   string
					p, t int64
				}{"D", 3, 200},
			),
			budget: minorYuan(4500),
			final: map[string]int64{
				"A": minorYuan(920), "B": minorYuan(1750),
				"C": minorYuan(570), "D": minorYuan(1260),
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res, err := Calculate("2026-12", params, tc.expenses, tc.payers)
			if err != nil {
				t.Fatal(err)
			}
			if res.BudgetMinor != tc.budget {
				t.Fatalf("budget=%d want %d", res.BudgetMinor, tc.budget)
			}
			if res.TotalChargesMinor != tc.budget {
				t.Fatalf("total charges=%d want budget %d", res.TotalChargesMinor, tc.budget)
			}
			got := finalMap(res)
			for id, want := range tc.final {
				if got[id] != want {
					t.Fatalf("%s final=%d want %d", id, got[id], want)
				}
			}
			if len(got) != len(tc.final) {
				t.Fatalf("charges count=%d want %d", len(got), len(tc.final))
			}
		})
	}
}

func TestBillingRoundingAdjustmentDetails(t *testing.T) {
	params := DefaultParams()
	res, err := Calculate("2026-12", params,
		[]Expense{shared("s", minorYuan(3000))},
		payers(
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
		))
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]Charge{}
	for _, c := range res.Charges {
		byID[c.AccountID] = c
	}
	if a := byID["A"]; a.OrdinaryRoundedMinor != minorYuan(980) || a.AdjustmentMinor != minorYuan(10) || a.FinalMinor != minorYuan(990) {
		t.Fatalf("A rounding: %+v", a)
	}
	if c := byID["C"]; c.Components.ProfilesMicros != 632_812_500 || c.Components.ServersMicros != 337_500_000 || c.Components.TrafficMicros != 450_000_000 {
		t.Fatalf("C components: %+v", c.Components)
	}
	// Budget must be rounded to a multiple of 10 ₮, deviation goes to the fund.
	res2, err := Calculate("2026-12", params,
		[]Expense{shared("s", minorYuan(1234))},
		payers(struct {
			id   string
			p, t int64
		}{"A", 1, 10}))
	if err != nil {
		t.Fatal(err)
	}
	if res2.BudgetMinor%minorYuan(10) != 0 {
		t.Fatalf("budget not multiple of 10 ₮: %d", res2.BudgetMinor)
	}
	if res2.FundRoundingMicros == 0 {
		t.Fatal("expected nonzero fund rounding deviation")
	}
	if res2.TotalChargesMinor != res2.BudgetMinor {
		t.Fatalf("total=%d budget=%d", res2.TotalChargesMinor, res2.BudgetMinor)
	}
}

func TestBillingEdgeCases(t *testing.T) {
	params := DefaultParams()
	// N=0: no charges, but budget remains computed; no divide by zero.
	res, err := Calculate("2026-12", params, []Expense{shared("s", minorYuan(1000))}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Charges) != 0 || res.BudgetMinor != minorYuan(1500) {
		t.Fatalf("N=0 result: %+v", res)
	}
	// C_sh=0.
	res, err = Calculate("2026-12", params, []Expense{{ExpenseID: "ex", Contour: ContourExclusive, AmountTrafficMinor: minorYuan(1000), FXRateMicros: 1_000_000, Status: ExpenseActive}},
		payers(struct {
			id   string
			p, t int64
		}{"A", 1, 10}))
	if err != nil || res.BudgetMinor != 0 || res.TotalChargesMinor != 0 {
		t.Fatalf("C_sh=0: %+v err=%v", res, err)
	}
	// P=0 and T=0: components split equally between N payers.
	res, err = Calculate("2026-12", params, []Expense{shared("s", minorYuan(1000))},
		payers(
			struct {
				id   string
				p, t int64
			}{"A", 0, 0},
			struct {
				id   string
				p, t int64
			}{"B", 0, 0},
		))
	if err != nil {
		t.Fatal(err)
	}
	if res.TotalChargesMinor != res.BudgetMinor {
		t.Fatalf("P=T=0 total=%d budget=%d", res.TotalChargesMinor, res.BudgetMinor)
	}
	for id, v := range finalMap(res) {
		if v != minorYuan(750) {
			t.Fatalf("P=T=0 %s=%d want 750 ₮", id, v)
		}
	}
	// Planned and completed expenses do not affect the budget.
	planned := shared("p", minorYuan(500))
	planned.Status = ExpensePlanned
	completed := shared("c", minorYuan(500))
	completed.Status = ExpenseCompleted
	res, err = Calculate("2026-12", params, []Expense{planned, completed}, payers(struct {
		id   string
		p, t int64
	}{"A", 1, 1}))
	if err != nil || res.BudgetMinor != 0 {
		t.Fatalf("inactive expenses included: %+v err=%v", res, err)
	}
}

func TestBillingForecastMedianAndConversion(t *testing.T) {
	f, err := Forecast([3]int64{1000, 2000, 3000}, [3]int64{10, 30, 60})
	if err != nil || f != 2500 {
		t.Fatalf("forecast=%d err=%v", f, err)
	}
	// 100*10 + 200*30 + 300*60 = 25000 / 100 = 250, but values in minor units.
	f, err = Forecast([3]int64{100, 200, 301}, [3]int64{10, 30, 60})
	if err != nil || f != 251 { // 251.6 -> 252? 1000+6000+18060=25060+50=25110/100=251
		t.Fatalf("forecast rounding=%d err=%v", f, err)
	}
	if _, err := Forecast([3]int64{1, 2, 3}, [3]int64{50, 50, 50}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("expected invalid weights, got %v", err)
	}
	med, err := Median([]int64{300, 100, 200})
	if err != nil || med != 200 {
		t.Fatalf("median odd=%d err=%v", med, err)
	}
	med, err = Median([]int64{100, 200, 300, 400})
	if err != nil || med != 250 {
		t.Fatalf("median even=%d err=%v", med, err)
	}
	if _, err := Median(nil); !errors.Is(err, ErrInvalid) {
		t.Fatalf("expected invalid median, got %v", err)
	}
	converted, err := ConvertMinor(12345, 1_000_000)
	if err != nil || converted != 12345 {
		t.Fatalf("conversion=%d err=%v", converted, err)
	}
	converted, err = ConvertMinor(101, 500_000) // 50.5 -> 51 half up
	if err != nil || converted != 51 {
		t.Fatalf("half-up conversion=%d err=%v", converted, err)
	}
	if _, err := ConvertMinor(-1, 1_000_000); !errors.Is(err, ErrInvalid) {
		t.Fatalf("negative conversion: %v", err)
	}
}

func TestBillingSchemaImmutabilityAndClosedPeriod(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "billing.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	store, err := Open(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Open(ctx, db); err != nil {
		t.Fatalf("reopen schema: %v", err)
	}
	if _, err := store.db.ExecContext(ctx, `INSERT INTO billing_parameters(period_id,reserve_rate_bp,model_version,forecast_weights_json,fx_rub_per_traffic_micros,debt_notice_days,version,created_at,created_by)
 VALUES('2026-12',5000,'billing-model-v1','[10,30,60]',1000000,30,1,'2026-12-01T00:00:00Z','admin')`); err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.ExecContext(ctx, `INSERT INTO expenses(expense_id,purpose,contour,original_amount_minor,original_currency,fx_rate_micros,amount_traffic_minor,period_start,period_end,status,version,created_at,updated_at)
 VALUES('s1','server','shared',300000,'RUB',1000000,300000,'2026-12-01','2026-12-31','active',1,'2026-12-01T00:00:00Z','2026-12-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.ExecContext(ctx, `INSERT INTO billing_periods(period_id,status,budget_minor,params_version,closed_at,closed_by,close_operation_id,version)
 VALUES('2026-12','closed',450000,1,'2026-12-31T21:00:00Z','admin','op-close-1',2)`); err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.ExecContext(ctx, `INSERT INTO period_charges(period_id,account_id,charge_minor,components_micros_json,inputs_json,rounding_adjustment_minor)
 VALUES('2026-12','acc-1',450000,'{}','{}',0)`); err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.ExecContext(ctx, `INSERT INTO ledger_entries(entry_id,account_id,period_id,kind,amount_minor,operation_id,actor_id,created_at)
 VALUES('e1','acc-1','2026-12','charge',-450000,'op-charge-1','system','2026-12-31T21:00:01Z')`); err != nil {
		t.Fatal(err)
	}
	// Second charge for the same account+period is rejected by the partial unique index.
	if _, err := store.db.ExecContext(ctx, `INSERT INTO ledger_entries(entry_id,account_id,period_id,kind,amount_minor,operation_id,actor_id,created_at)
 VALUES('e2','acc-1','2026-12','charge',-450000,'op-charge-2','system','2026-12-31T21:00:02Z')`); err == nil {
		t.Fatal("duplicate charge for account+period must be rejected")
	}
	// Idempotent repeat operation_id is rejected by UNIQUE; new entry_id with same operation_id fails.
	if _, err := store.db.ExecContext(ctx, `INSERT INTO ledger_entries(entry_id,account_id,period_id,kind,amount_minor,operation_id,actor_id,created_at)
 VALUES('e3','acc-2',NULL,'topup',1000,'op-charge-1','admin','2026-12-31T21:00:03Z')`); err == nil {
		t.Fatal("duplicate operation_id must be rejected")
	}
	// Ledger and period charges are immutable.
	for _, stmt := range []string{
		`UPDATE ledger_entries SET amount_minor=0 WHERE entry_id='e1'`,
		`DELETE FROM ledger_entries WHERE entry_id='e1'`,
		`UPDATE period_charges SET charge_minor=0 WHERE period_id='2026-12' AND account_id='acc-1'`,
		`DELETE FROM period_charges WHERE period_id='2026-12' AND account_id='acc-1'`,
	} {
		if _, err := store.db.ExecContext(ctx, stmt); err == nil {
			t.Fatalf("immutability trigger did not reject: %s", stmt)
		}
	}
	// Changing expenses/parameters after close does not rewrite period_charges.
	if _, err := store.db.ExecContext(ctx, `UPDATE expenses SET amount_traffic_minor=999999 WHERE expense_id='s1'`); err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.ExecContext(ctx, `UPDATE billing_parameters SET reserve_rate_bp=9000 WHERE period_id='2026-12'`); err != nil {
		t.Fatal(err)
	}
	var charge int64
	if err := store.db.QueryRowContext(ctx, `SELECT charge_minor FROM period_charges WHERE period_id='2026-12' AND account_id='acc-1'`).Scan(&charge); err != nil {
		t.Fatal(err)
	}
	if charge != 450000 {
		t.Fatalf("closed charge changed: %d", charge)
	}
	// Fund and debt notice schema constraints.
	if _, err := store.db.ExecContext(ctx, `INSERT INTO fund_entries(fund_entry_id,period_id,kind,amount_minor,balance_minor_after,created_at)
 VALUES('f1','2026-12','rounding',100,100,'2026-12-31T21:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.ExecContext(ctx, `INSERT INTO debt_notices(notice_id,account_id,period_id,balance_minor,status,created_at)
 VALUES('n1','acc-1','2026-12',-100,'open','2026-12-31T21:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.ExecContext(ctx, `INSERT INTO debt_notices(notice_id,account_id,period_id,balance_minor,status,created_at)
 VALUES('n2','acc-1','2026-12',-100,'unknown','2026-12-31T21:00:00Z')`); err == nil {
		t.Fatal("unknown debt notice status must be rejected")
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
}
