package billing

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
)

type PeriodInputs struct {
	Payers        []Payer
	Complete      bool
	SourceVersion string
}

// PeriodSource supplies payer inputs and completeness from M19 Usage
// Accounting. Production composition wires an adapter to usage.Service; tests
// and other callers can provide a deterministic source.
type PeriodSource interface {
	BillingInputs(ctx context.Context, periodID string) (PeriodInputs, error)
}

func (s *Service) SetPeriodSource(source PeriodSource) { s.source = source }

type PeriodPreview struct {
	PeriodID         string   `json:"period_id"`
	Status           string   `json:"status"`
	Version          int64    `json:"version"`
	Complete         bool     `json:"complete"`
	SourceVersion    string   `json:"source_version,omitempty"`
	SharedCostMinor  int64    `json:"shared_cost_minor"`
	BudgetMinor      int64    `json:"budget_minor"`
	N                int64    `json:"n"`
	PProfilesMicros  int64    `json:"p_profiles_micros"`
	TTrafficBytes    int64    `json:"t_traffic_bytes"`
	Charges          []Charge `json:"charges"`
	FundBalanceMinor int64    `json:"fund_balance_minor"`
	Params           Params   `json:"params"`
	Currency         string   `json:"currency"`
}

type ChargeResult struct {
	AccountID       string `json:"account_id"`
	FinalMinor      int64  `json:"charge_minor"`
	AdjustmentMinor int64  `json:"rounding_adjustment_minor"`
}

type CloseResult struct {
	PeriodID          string         `json:"period_id"`
	BudgetMinor       int64          `json:"budget_minor"`
	SharedCostMinor   int64          `json:"shared_cost_minor"`
	TotalChargesMinor int64          `json:"total_charges_minor"`
	Charges           []ChargeResult `json:"charges"`
	FundBalanceMinor  int64          `json:"fund_balance_minor"`
	Notices           []DebtNotice   `json:"notices"`
	Version           int64          `json:"version"`
}

type CloseRequest struct {
	PeriodID        string
	OperationID     string
	ExpectedVersion int64
	ActorID         string
	Confirm         bool
}

func periodBounds(periodID string) (string, string, error) {
	t, err := time.Parse("2006-01", periodID)
	if err != nil {
		return "", "", ErrInvalid
	}
	start := t.Format("2006-01-02")
	next := t.AddDate(0, 1, 0).Format("2006-01-02")
	return start, next, nil
}

func loadParams(ctx context.Context, q execQuerier, periodID string) (Params, int64, error) {
	var p Params
	var weightsJSON string
	var version int64
	err := q.QueryRowContext(ctx, `SELECT reserve_rate_bp,model_version,forecast_weights_json,fx_rub_per_traffic_micros,debt_notice_days,version
 FROM billing_parameters WHERE period_id=?`, periodID).Scan(&p.ReserveRateBP, &p.ModelVersion, &weightsJSON, &p.FXRubPerTrafficMicros, &p.DebtNoticeDays, &version)
	if errors.Is(err, sql.ErrNoRows) {
		return DefaultParams(), 0, nil
	}
	if err != nil {
		return Params{}, 0, err
	}
	if err := json.Unmarshal([]byte(weightsJSON), &p.ForecastWeights); err != nil {
		return Params{}, 0, err
	}
	if err := p.Validate(); err != nil {
		return Params{}, 0, err
	}
	return p, version, nil
}

func loadPeriodExpenses(ctx context.Context, q execQuerier, start, next string) ([]Expense, error) {
	rows, err := q.QueryContext(ctx, `SELECT expense_id,node_id,purpose,contour,original_amount_minor,original_currency,
 fx_rate_micros,amount_traffic_minor,period_start,period_end,planned_change,status,version
 FROM expenses WHERE contour='shared' AND status='active' AND period_start < ? AND period_end >= ? ORDER BY expense_id`, next, start)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Expense, 0)
	for rows.Next() {
		var e Expense
		var nodeID, planned sql.NullString
		var contour, status string
		if err := rows.Scan(&e.ExpenseID, &nodeID, &e.Purpose, &contour, &e.OriginalAmountMinor, &e.OriginalCurrency,
			&e.FXRateMicros, &e.AmountTrafficMinor, &e.PeriodStart, &e.PeriodEnd, &planned, &status, &e.Version); err != nil {
			return nil, err
		}
		e.NodeID, e.PlannedChange, e.Contour, e.Status = nodeID.String, planned.String, Contour(contour), ExpenseStatus(status)
		out = append(out, e)
	}
	return out, rows.Err()
}

func (s *Service) PreviewPeriod(ctx context.Context, periodID string) (PeriodPreview, error) {
	start, next, err := periodBounds(periodID)
	if err != nil {
		return PeriodPreview{}, err
	}
	if s.source == nil {
		return PeriodPreview{}, ErrInvalid
	}
	inputs, err := s.source.BillingInputs(ctx, periodID)
	if err != nil {
		return PeriodPreview{}, err
	}
	params, paramsVersion, err := loadParams(ctx, s.store.db, periodID)
	if err != nil {
		return PeriodPreview{}, err
	}
	expenses, err := loadPeriodExpenses(ctx, s.store.db, start, next)
	if err != nil {
		return PeriodPreview{}, err
	}
	calc, err := Calculate(periodID, params, expenses, inputs.Payers)
	if err != nil {
		return PeriodPreview{}, err
	}
	preview := PeriodPreview{
		PeriodID: periodID, Status: "open", Version: 0, Complete: inputs.Complete,
		SourceVersion: inputs.SourceVersion, SharedCostMinor: calc.SharedCostMinor, BudgetMinor: calc.BudgetMinor,
		N: calc.N, PProfilesMicros: calc.PProfilesMicros, TTrafficBytes: calc.TTrafficBytes,
		Charges: calc.Charges, Params: params, Currency: "TRAFFIC",
	}
	var status string
	var version int64
	err = s.store.db.QueryRowContext(ctx, `SELECT status,version FROM billing_periods WHERE period_id=?`, periodID).Scan(&status, &version)
	if err == nil {
		preview.Status, preview.Version = status, version
	} else if !errors.Is(err, sql.ErrNoRows) {
		return PeriodPreview{}, err
	}
	fund, err := s.Fund(ctx, periodID)
	if err != nil {
		return PeriodPreview{}, err
	}
	// The preview shows the carried fund balance, not only entries of this period.
	allFund, err := s.Fund(ctx, "")
	if err != nil {
		return PeriodPreview{}, err
	}
	preview.FundBalanceMinor = allFund.BalanceMinor
	if preview.FundBalanceMinor == 0 {
		preview.FundBalanceMinor = fund.BalanceMinor
	}
	_ = paramsVersion
	return preview, nil
}

func latestFundBalance(ctx context.Context, q execQuerier) (int64, error) {
	var balance int64
	err := q.QueryRowContext(ctx, `SELECT balance_minor_after FROM fund_entries ORDER BY rowid DESC LIMIT 1`).Scan(&balance)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return balance, err
}

func insertFund(ctx context.Context, q execQuerier, periodID, kind string, amount int64, operationID, reason, now string) (int64, error) {
	balance, err := latestFundBalance(ctx, q)
	if err != nil {
		return 0, err
	}
	balance += amount
	id, err := uuid.NewRandom()
	if err != nil {
		return 0, err
	}
	_, err = q.ExecContext(ctx, `INSERT INTO fund_entries(fund_entry_id,period_id,kind,amount_minor,balance_minor_after,operation_id,reason,created_at)
 VALUES(?,?,?,?,?,?,?,?)`, id.String(), periodID, kind, amount, balance, nullStringValue(operationID), nullStringValue(reason), now)
	return balance, err
}

func microsToMinor(v int64) int64 {
	if v >= 0 {
		return (v + MinorScale/2) / MinorScale
	}
	return -((-v + MinorScale/2) / MinorScale)
}

func negativeSince(ctx context.Context, q execQuerier, accountID string) (time.Time, bool, error) {
	rows, err := q.QueryContext(ctx, `SELECT amount_minor,created_at FROM ledger_entries WHERE account_id=? ORDER BY created_at,entry_id`, accountID)
	if err != nil {
		return time.Time{}, false, err
	}
	defer rows.Close()
	var running int64
	var start time.Time
	var hasStart bool
	for rows.Next() {
		var amount int64
		var createdAt string
		if err := rows.Scan(&amount, &createdAt); err != nil {
			return time.Time{}, false, err
		}
		running += amount
		if running >= 0 {
			hasStart = false
			continue
		}
		if !hasStart {
			t, err := time.Parse(time.RFC3339, createdAt)
			if err != nil {
				return time.Time{}, false, err
			}
			start, hasStart = t, true
		}
	}
	return start, hasStart, rows.Err()
}

func (s *Service) ClosePeriod(ctx context.Context, req CloseRequest) (CloseResult, error) {
	if !req.Confirm || req.OperationID == "" || req.PeriodID == "" || req.ActorID == "" || req.ExpectedVersion < 0 {
		return CloseResult{}, ErrInvalid
	}
	start, next, err := periodBounds(req.PeriodID)
	if err != nil {
		return CloseResult{}, err
	}
	if s.source == nil {
		return CloseResult{}, ErrInvalid
	}
	var out CloseResult
	err = s.store.withImmediate(ctx, func(conn *sql.Conn) error {
		var status string
		var version int64
		var closeOp sql.NullString
		var budget int64
		err := conn.QueryRowContext(ctx, `SELECT status,version,close_operation_id,budget_minor FROM billing_periods WHERE period_id=?`, req.PeriodID).Scan(&status, &version, &closeOp, &budget)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			status, version, closeOp, budget = "open", 0, sql.NullString{}, 0
		case err != nil:
			return err
		case status == "closed":
			if closeOp.String != req.OperationID {
				return ErrPeriodClosed
			}
			var err error
			out, err = loadCloseResult(ctx, conn, req.PeriodID)
			return err
		}
		if version != req.ExpectedVersion {
			return ErrVersionConflict
		}
		inputs, err := s.source.BillingInputs(ctx, req.PeriodID)
		if err != nil {
			return err
		}
		if !inputs.Complete {
			return ErrPeriodIncomplete
		}
		params, paramsVersion, err := loadParams(ctx, conn, req.PeriodID)
		if err != nil {
			return err
		}
		if paramsVersion == 0 {
			paramsVersion = 1
		}
		expenses, err := loadPeriodExpenses(ctx, conn, start, next)
		if err != nil {
			return err
		}
		calc, err := Calculate(req.PeriodID, params, expenses, inputs.Payers)
		if err != nil {
			return err
		}
		now := time.Now().UTC()
		nowStr := now.Format(time.RFC3339)
		result := CloseResult{
			PeriodID: req.PeriodID, BudgetMinor: calc.BudgetMinor, SharedCostMinor: calc.SharedCostMinor,
			TotalChargesMinor: calc.TotalChargesMinor, Charges: make([]ChargeResult, 0, len(calc.Charges)),
			Version: version + 1,
		}
		for _, c := range calc.Charges {
			components, _ := json.Marshal(c.Components)
			inputsJSON, _ := json.Marshal(StatementInputs{
				ProfilesMicros: c.ProfilesMicros, TrafficBytes: c.TrafficBytes,
				PProfiles: calc.PProfilesMicros, TTraffic: calc.TTrafficBytes, N: calc.N,
			})
			if _, err := conn.ExecContext(ctx, `INSERT INTO period_charges(period_id,account_id,charge_minor,components_micros_json,inputs_json,rounding_adjustment_minor)
 VALUES(?,?,?,?,?,?)`, req.PeriodID, c.AccountID, c.FinalMinor, string(components), string(inputsJSON), c.AdjustmentMinor); err != nil {
				return err
			}
			if c.FinalMinor != 0 {
				entryID := uuid.NewSHA1(uuid.NameSpaceOID, []byte("charge|"+req.PeriodID+"|"+c.AccountID)).String()
				opID := req.OperationID + "/charge/" + c.AccountID
				_, err := conn.ExecContext(ctx, `INSERT INTO ledger_entries(entry_id,account_id,period_id,kind,amount_minor,currency,operation_id,actor_id,created_at)
 VALUES(?,?,?,'charge',?,'TRAFFIC',?,?,?)`, entryID, c.AccountID, req.PeriodID, -c.FinalMinor, opID, req.ActorID, nowStr)
				if err != nil {
					return err
				}
				if _, err := addBalance(ctx, conn, c.AccountID, -c.FinalMinor, nowStr); err != nil {
					return err
				}
			}
			result.Charges = append(result.Charges, ChargeResult{AccountID: c.AccountID, FinalMinor: c.FinalMinor, AdjustmentMinor: c.AdjustmentMinor})
		}
		// Fund: rounding deviation, reserve surplus or deficit coverage.
		if dev := microsToMinor(calc.FundRoundingMicros); dev != 0 {
			balance, err := insertFund(ctx, conn, req.PeriodID, "rounding", dev, req.OperationID, "budget rounding deviation", nowStr)
			if err != nil {
				return err
			}
			result.FundBalanceMinor = balance
		}
		if calc.N == 0 {
			if calc.BudgetMinor != 0 {
				balance, err := insertFund(ctx, conn, req.PeriodID, "deficit_cover", -calc.BudgetMinor, req.OperationID, "no payers in period", nowStr)
				if err != nil {
					return err
				}
				result.FundBalanceMinor = balance
			}
		} else {
			reserve := calc.BudgetMinor - calc.SharedCostMinor
			switch {
			case reserve > 0:
				balance, err := insertFund(ctx, conn, req.PeriodID, "reserve", reserve, req.OperationID, "reserve collected", nowStr)
				if err != nil {
					return err
				}
				result.FundBalanceMinor = balance
			case reserve < 0:
				balance, err := insertFund(ctx, conn, req.PeriodID, "deficit_cover", reserve, req.OperationID, "budget below shared cost", nowStr)
				if err != nil {
					return err
				}
				result.FundBalanceMinor = balance
			}
		}
		if result.FundBalanceMinor == 0 {
			balance, err := latestFundBalance(ctx, conn)
			if err != nil {
				return err
			}
			result.FundBalanceMinor = balance
		}
		// Debt notices: notify only after the configured prolonged-negative threshold.
		rows, err := conn.QueryContext(ctx, `SELECT account_id,balance_minor FROM account_balances WHERE balance_minor<0 ORDER BY account_id`)
		if err != nil {
			return err
		}
		type negativeAcc struct {
			account string
			balance int64
		}
		var negatives []negativeAcc
		for rows.Next() {
			var a negativeAcc
			if err := rows.Scan(&a.account, &a.balance); err != nil {
				rows.Close()
				return err
			}
			negatives = append(negatives, a)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return err
		}
		rows.Close()
		noticeDays := params.DebtNoticeDays
		if noticeDays <= 0 {
			noticeDays = DefaultParams().DebtNoticeDays
		}
		for _, a := range negatives {
			since, has, err := negativeSince(ctx, conn, a.account)
			if err != nil {
				return err
			}
			if !has || now.Sub(since) < time.Duration(noticeDays)*24*time.Hour {
				continue
			}
			var existing int
			if err := conn.QueryRowContext(ctx, `SELECT COUNT(*) FROM debt_notices WHERE account_id=? AND period_id=?`, a.account, req.PeriodID).Scan(&existing); err != nil {
				return err
			}
			if existing > 0 {
				continue
			}
			id, err := uuid.NewRandom()
			if err != nil {
				return err
			}
			notice := DebtNotice{
				NoticeID: id.String(), AccountID: a.account, PeriodID: req.PeriodID,
				BalanceMinor: a.balance, Status: "open", CreatedAt: nowStr,
			}
			if _, err := conn.ExecContext(ctx, `INSERT INTO debt_notices(notice_id,account_id,period_id,balance_minor,status,created_at)
 VALUES(?,?,?,?,?,?)`, notice.NoticeID, notice.AccountID, notice.PeriodID, notice.BalanceMinor, notice.Status, notice.CreatedAt); err != nil {
				return err
			}
			if err := writeAudit(ctx, conn, req.OperationID, req.ActorID, "debt_notice.create", notice.NoticeID, "ok", notice, nowStr); err != nil {
				return err
			}
			result.Notices = append(result.Notices, notice)
		}
		// Persist period state.
		if version == 0 {
			_, err = conn.ExecContext(ctx, `INSERT INTO billing_periods(period_id,status,budget_minor,params_version,closed_at,closed_by,close_operation_id,version)
 VALUES (?,?,?,?,?,?,?,1)`, req.PeriodID, "closed", calc.BudgetMinor, paramsVersion, nowStr, req.ActorID, req.OperationID)
		} else {
			_, err = conn.ExecContext(ctx, `UPDATE billing_periods SET status='closed',budget_minor=?,params_version=?,closed_at=?,closed_by=?,close_operation_id=?,version=version+1
 WHERE period_id=? AND version=?`, calc.BudgetMinor, paramsVersion, nowStr, req.ActorID, req.OperationID, req.PeriodID, version)
		}
		if err != nil {
			return err
		}
		if err := writeAudit(ctx, conn, req.OperationID, req.ActorID, "period.close", req.PeriodID, "ok", map[string]any{"budget_minor": calc.BudgetMinor, "n": calc.N}, nowStr); err != nil {
			return err
		}
		out = result
		return nil
	})
	return out, err
}

func loadCloseResult(ctx context.Context, q execQuerier, periodID string) (CloseResult, error) {
	var out CloseResult
	out.PeriodID = periodID
	var status string
	var budget int64
	var version int64
	if err := q.QueryRowContext(ctx, `SELECT status,budget_minor,version FROM billing_periods WHERE period_id=?`, periodID).Scan(&status, &budget, &version); err != nil {
		return CloseResult{}, err
	}
	out.BudgetMinor, out.Version = budget, version
	rows, err := q.QueryContext(ctx, `SELECT account_id,charge_minor,rounding_adjustment_minor FROM period_charges WHERE period_id=? ORDER BY account_id`, periodID)
	if err != nil {
		return CloseResult{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var c ChargeResult
		if err := rows.Scan(&c.AccountID, &c.FinalMinor, &c.AdjustmentMinor); err != nil {
			return CloseResult{}, err
		}
		out.Charges = append(out.Charges, c)
		out.TotalChargesMinor += c.FinalMinor
	}
	if err := rows.Err(); err != nil {
		return CloseResult{}, err
	}
	balance, err := latestFundBalance(ctx, q)
	if err != nil {
		return CloseResult{}, err
	}
	out.FundBalanceMinor = balance
	noticeRows, err := q.QueryContext(ctx, `SELECT notice_id,account_id,period_id,balance_minor,status,created_at FROM debt_notices WHERE period_id=? ORDER BY notice_id`, periodID)
	if err != nil {
		return CloseResult{}, err
	}
	defer noticeRows.Close()
	for noticeRows.Next() {
		var n DebtNotice
		if err := noticeRows.Scan(&n.NoticeID, &n.AccountID, &n.PeriodID, &n.BalanceMinor, &n.Status, &n.CreatedAt); err != nil {
			return CloseResult{}, err
		}
		out.Notices = append(out.Notices, n)
	}
	return out, noticeRows.Err()
}
