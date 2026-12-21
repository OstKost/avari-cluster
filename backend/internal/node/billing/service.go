package billing

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
)

type BalanceView struct {
	AccountID    string `json:"account_id"`
	BalanceMinor int64  `json:"balance_minor"`
	Currency     string `json:"currency"`
	Version      int64  `json:"version"`
	UpdatedAt    string `json:"updated_at"`
}

type LedgerEntry struct {
	EntryID           string `json:"entry_id"`
	AccountID         string `json:"account_id"`
	PeriodID          string `json:"period_id,omitempty"`
	Kind              string `json:"kind"`
	AmountMinor       int64  `json:"amount_minor"`
	Currency          string `json:"currency"`
	OperationID       string `json:"operation_id"`
	ActorID           string `json:"actor_id"`
	Reason            string `json:"reason,omitempty"`
	PaymentMethod     string `json:"payment_method,omitempty"`
	ExternalReference string `json:"external_reference,omitempty"`
	PaidAt            string `json:"paid_at,omitempty"`
	CreatedAt         string `json:"created_at"`
}

type StatementInputs struct {
	ProfilesMicros int64 `json:"profiles_micros"`
	TrafficBytes   int64 `json:"traffic_bytes"`
	PProfiles      int64 `json:"p_profiles_micros"`
	TTraffic       int64 `json:"t_traffic_bytes"`
	N              int64 `json:"n"`
}

type StatementView struct {
	PeriodID           string          `json:"period_id"`
	AccountID          string          `json:"account_id"`
	State              string          `json:"state"`
	ChargeMinor        int64           `json:"charge_minor"`
	Components         Components      `json:"components"`
	Inputs             StatementInputs `json:"inputs"`
	RoundingAdjustment int64           `json:"rounding_adjustment_minor"`
	Currency           string          `json:"currency"`
}

type RecommendationView struct {
	AccountID             string `json:"account_id"`
	ForecastChargeMinor   int64  `json:"forecast_charge_minor"`
	CurrentBalanceMinor   int64  `json:"current_balance_minor"`
	RecommendedTopUpMinor int64  `json:"recommended_top_up_minor"`
	Currency              string `json:"currency"`
}

type TopUpRequest struct {
	AccountID         string `json:"account_id"`
	AmountMinor       int64  `json:"amount_minor"`
	PaidAt            string `json:"paid_at"`
	PaymentMethod     string `json:"payment_method"`
	ExternalReference string `json:"external_reference"`
	Note              string `json:"note"`
}

type AdjustmentRequest struct {
	AccountID         string `json:"account_id"`
	PeriodID          string `json:"period_id"`
	AmountMinor       int64  `json:"amount_minor"`
	Reason            string `json:"reason"`
	ExternalReference string `json:"external_reference"`
}

type ExpensePatch struct {
	Purpose             *string        `json:"purpose,omitempty"`
	Contour             *Contour       `json:"contour,omitempty"`
	OriginalAmountMinor *int64         `json:"original_amount_minor,omitempty"`
	OriginalCurrency    *string        `json:"original_currency,omitempty"`
	FXRateMicros        *int64         `json:"fx_rate_micros,omitempty"`
	PeriodStart         *string        `json:"period_start,omitempty"`
	PeriodEnd           *string        `json:"period_end,omitempty"`
	PlannedChange       *string        `json:"planned_change,omitempty"`
	Status              *ExpenseStatus `json:"status,omitempty"`
}

type FundEntry struct {
	FundEntryID  string `json:"fund_entry_id"`
	PeriodID     string `json:"period_id"`
	Kind         string `json:"kind"`
	AmountMinor  int64  `json:"amount_minor"`
	BalanceAfter int64  `json:"balance_minor_after"`
	OperationID  string `json:"operation_id,omitempty"`
	Reason       string `json:"reason,omitempty"`
	CreatedAt    string `json:"created_at"`
}

type FundView struct {
	PeriodID     string      `json:"period_id,omitempty"`
	BalanceMinor int64       `json:"balance_minor"`
	Entries      []FundEntry `json:"entries"`
}

type DebtNotice struct {
	NoticeID       string `json:"notice_id"`
	AccountID      string `json:"account_id"`
	PeriodID       string `json:"period_id"`
	BalanceMinor   int64  `json:"balance_minor"`
	Status         string `json:"status"`
	CreatedAt      string `json:"created_at"`
	AcknowledgedBy string `json:"acknowledged_by,omitempty"`
	AcknowledgedAt string `json:"acknowledged_at,omitempty"`
}

type DebtView struct {
	AccountID    string       `json:"account_id"`
	BalanceMinor int64        `json:"balance_minor"`
	Notices      []DebtNotice `json:"notices"`
}

type AuditEvent struct {
	Sequence    int64  `json:"sequence"`
	At          string `json:"at"`
	OperationID string `json:"operation_id"`
	ActorID     string `json:"actor_id"`
	Action      string `json:"action"`
	ResourceID  string `json:"resource_id"`
	Outcome     string `json:"outcome"`
	DetailsJSON string `json:"details_json,omitempty"`
}

type Service struct {
	store  *Store
	source PeriodSource
}

func NewService(store *Store) (*Service, error) {
	if store == nil {
		return nil, ErrInvalid
	}
	return &Service{store: store}, nil
}

func (s *Service) Store() *Store { return s.store }

func (s *Store) withImmediate(ctx context.Context, fn func(*sql.Conn) error) error {
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		return err
	}
	if err := fn(conn); err != nil {
		conn.ExecContext(context.Background(), "ROLLBACK")
		return err
	}
	if _, err := conn.ExecContext(ctx, "COMMIT"); err != nil {
		conn.ExecContext(context.Background(), "ROLLBACK")
		return err
	}
	return nil
}

type execQuerier interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func payloadHash(v any) string {
	raw, _ := json.Marshal(v)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func getOperation(ctx context.Context, q execQuerier, operationID, hash string) (string, bool, error) {
	var storedHash, result string
	err := q.QueryRowContext(ctx, `SELECT payload_hash,result_json FROM billing_operations WHERE operation_id=?`, operationID).Scan(&storedHash, &result)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	if storedHash != hash {
		return "", false, ErrOperationConflict
	}
	return result, true, nil
}

func saveOperation(ctx context.Context, q execQuerier, operationID, hash, kind, resourceID, resultJSON, now string) error {
	_, err := q.ExecContext(ctx, `INSERT INTO billing_operations(operation_id,payload_hash,kind,resource_id,result_json,created_at)
 VALUES(?,?,?,?,?,?)`, operationID, hash, kind, resourceID, resultJSON, now)
	return err
}

func writeAudit(ctx context.Context, q execQuerier, operationID, actor, action, resourceID, outcome string, details any, now string) error {
	raw, _ := json.Marshal(details)
	_, err := q.ExecContext(ctx, `INSERT INTO billing_audit(at,operation_id,actor_id,action,resource_id,outcome,details_json)
 VALUES(?,?,?,?,?,?,?)`, now, operationID, actor, action, resourceID, outcome, string(raw))
	return err
}

func (s *Service) Balance(ctx context.Context, accountID string) (BalanceView, error) {
	if accountID == "" {
		return BalanceView{}, ErrInvalid
	}
	view := BalanceView{AccountID: accountID, Currency: "TRAFFIC"}
	err := s.store.db.QueryRowContext(ctx, `SELECT balance_minor,version,updated_at FROM account_balances WHERE account_id=?`, accountID).Scan(&view.BalanceMinor, &view.Version, &view.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return view, nil
	}
	return view, err
}

func (s *Service) Ledger(ctx context.Context, accountID, periodID string, cursor, limit int) ([]LedgerEntry, error) {
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	if cursor < 0 {
		return nil, ErrInvalid
	}
	query := `SELECT entry_id,account_id,COALESCE(period_id,''),kind,amount_minor,currency,operation_id,actor_id,
 COALESCE(reason,''),COALESCE(payment_method,''),COALESCE(external_reference,''),COALESCE(paid_at,''),created_at
 FROM ledger_entries`
	args := []any{}
	where := ""
	if accountID != "" {
		where += ` AND account_id=?`
		args = append(args, accountID)
	}
	if periodID != "" {
		where += ` AND period_id=?`
		args = append(args, periodID)
	}
	if len(where) > 0 {
		query += ` WHERE 1=1` + where
	}
	query += ` ORDER BY created_at,entry_id LIMIT ? OFFSET ?`
	args = append(args, limit, cursor)
	rows, err := s.store.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]LedgerEntry, 0)
	for rows.Next() {
		var e LedgerEntry
		if err := rows.Scan(&e.EntryID, &e.AccountID, &e.PeriodID, &e.Kind, &e.AmountMinor, &e.Currency,
			&e.OperationID, &e.ActorID, &e.Reason, &e.PaymentMethod, &e.ExternalReference, &e.PaidAt, &e.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func (s *Service) Statement(ctx context.Context, accountID, periodID string) (StatementView, error) {
	if accountID == "" || periodID == "" {
		return StatementView{}, ErrInvalid
	}
	view := StatementView{AccountID: accountID, PeriodID: periodID, State: "closed", Currency: "TRAFFIC"}
	var componentsJSON, inputsJSON string
	err := s.store.db.QueryRowContext(ctx, `SELECT charge_minor,components_micros_json,inputs_json,rounding_adjustment_minor
 FROM period_charges WHERE period_id=? AND account_id=?`, periodID, accountID).Scan(&view.ChargeMinor, &componentsJSON, &inputsJSON, &view.RoundingAdjustment)
	if errors.Is(err, sql.ErrNoRows) {
		return StatementView{}, ErrNotFound
	}
	if err != nil {
		return StatementView{}, err
	}
	if err := json.Unmarshal([]byte(componentsJSON), &view.Components); err != nil {
		return StatementView{}, fmt.Errorf("components: %w", err)
	}
	if err := json.Unmarshal([]byte(inputsJSON), &view.Inputs); err != nil {
		return StatementView{}, fmt.Errorf("inputs: %w", err)
	}
	var status string
	if err := s.store.db.QueryRowContext(ctx, `SELECT status FROM billing_periods WHERE period_id=?`, periodID).Scan(&status); err == nil {
		view.State = status
	}
	return view, nil
}

func (s *Service) Recommendation(ctx context.Context, accountID string) (RecommendationView, error) {
	if accountID == "" {
		return RecommendationView{}, ErrInvalid
	}
	balance, err := s.Balance(ctx, accountID)
	if err != nil {
		return RecommendationView{}, err
	}
	rows, err := s.store.db.QueryContext(ctx, `SELECT charge_minor FROM period_charges WHERE account_id=? ORDER BY period_id DESC LIMIT 3`, accountID)
	if err != nil {
		return RecommendationView{}, err
	}
	defer rows.Close()
	var latest []int64
	for rows.Next() {
		var v int64
		if err := rows.Scan(&v); err != nil {
			return RecommendationView{}, err
		}
		latest = append(latest, v)
	}
	if err := rows.Err(); err != nil {
		return RecommendationView{}, err
	}
	var forecast int64
	switch len(latest) {
	case 0:
		forecast = 0
	case 1:
		forecast = latest[0]
	case 2:
		// recency weights for two available periods: 30 oldest + 60 latest / 90
		forecast = (latest[1]*30 + latest[0]*60 + 45) / 90
	default:
		// latest[0] is most recent, latest[2] is oldest.
		forecast, err = Forecast([3]int64{latest[2], latest[1], latest[0]}, DefaultParams().ForecastWeights)
		if err != nil {
			return RecommendationView{}, err
		}
	}
	view := RecommendationView{
		AccountID: accountID, ForecastChargeMinor: forecast, CurrentBalanceMinor: balance.BalanceMinor,
		RecommendedTopUpMinor: forecast - balance.BalanceMinor, Currency: "TRAFFIC",
	}
	if view.RecommendedTopUpMinor < 0 {
		view.RecommendedTopUpMinor = 0
	}
	return view, nil
}

func validExpense(e Expense) bool {
	if e.Purpose == "" || e.OriginalCurrency == "" || e.PeriodStart == "" || e.PeriodEnd == "" ||
		e.OriginalAmountMinor < 0 || e.FXRateMicros <= 0 || e.PeriodStart > e.PeriodEnd {
		return false
	}
	switch e.Contour {
	case ContourShared, ContourExclusive:
	default:
		return false
	}
	switch e.Status {
	case ExpenseActive, ExpensePlanned, ExpenseCompleted:
	default:
		return false
	}
	return true
}

func (s *Service) CreateExpense(ctx context.Context, operationID string, e Expense, actor string) (Expense, bool, error) {
	if operationID == "" || actor == "" || !validExpense(e) {
		return Expense{}, false, ErrInvalid
	}
	amount, err := ConvertMinor(e.OriginalAmountMinor, e.FXRateMicros)
	if err != nil {
		return Expense{}, false, err
	}
	if e.AmountTrafficMinor != 0 && e.AmountTrafficMinor != amount {
		return Expense{}, false, ErrInvalid
	}
	e.AmountTrafficMinor = amount
	if e.ExpenseID == "" {
		id, err := uuid.NewRandom()
		if err != nil {
			return Expense{}, false, err
		}
		e.ExpenseID = id.String()
	}
	hash := payloadHash(struct {
		OpID string  `json:"operation_id"`
		E    Expense `json:"expense"`
	}{operationID, e})
	var created bool
	now := time.Now().UTC().Format(time.RFC3339)
	err = s.store.withImmediate(ctx, func(conn *sql.Conn) error {
		if raw, found, err := getOperation(ctx, conn, operationID, hash); err != nil {
			return err
		} else if found {
			if err := json.Unmarshal([]byte(raw), &e); err != nil {
				return err
			}
			return nil
		}
		_, err := conn.ExecContext(ctx, `INSERT INTO expenses(
 expense_id,node_id,purpose,contour,original_amount_minor,original_currency,fx_rate_micros,amount_traffic_minor,
 period_start,period_end,planned_change,status,version,created_at,updated_at)
 VALUES(?,?,?,?,?,?,?,?,?,?,?,?,1,?,?)`, e.ExpenseID, nullable(e.NodeID), e.Purpose, string(e.Contour),
			e.OriginalAmountMinor, e.OriginalCurrency, e.FXRateMicros, e.AmountTrafficMinor,
			e.PeriodStart, e.PeriodEnd, nullable(e.PlannedChange), string(e.Status), now, now)
		if err != nil {
			return err
		}
		e.Version = 1
		raw, _ := json.Marshal(e)
		if err := saveOperation(ctx, conn, operationID, hash, "expense.create", e.ExpenseID, string(raw), now); err != nil {
			return err
		}
		created = true
		return writeAudit(ctx, conn, operationID, actor, "expense.create", e.ExpenseID, "ok", e, now)
	})
	return e, created, err
}

func nullable(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func (s *Service) UpdateExpense(ctx context.Context, operationID, expenseID string, expectedVersion int64, patch ExpensePatch, actor string) (Expense, error) {
	if operationID == "" || expenseID == "" || actor == "" || expectedVersion < 1 {
		return Expense{}, ErrInvalid
	}
	hash := payloadHash(struct {
		OpID     string       `json:"operation_id"`
		ID       string       `json:"expense_id"`
		Expected int64        `json:"expected_version"`
		Patch    ExpensePatch `json:"patch"`
	}{operationID, expenseID, expectedVersion, patch})
	now := time.Now().UTC().Format(time.RFC3339)
	var out Expense
	err := s.store.withImmediate(ctx, func(conn *sql.Conn) error {
		if raw, found, err := getOperation(ctx, conn, operationID, hash); err != nil {
			return err
		} else if found {
			return json.Unmarshal([]byte(raw), &out)
		}
		var current Expense
		var nodeID, plannedChange sql.NullString
		var contour, status string
		err := conn.QueryRowContext(ctx, `SELECT expense_id,node_id,purpose,contour,original_amount_minor,original_currency,
 fx_rate_micros,amount_traffic_minor,period_start,period_end,planned_change,status,version FROM expenses WHERE expense_id=?`, expenseID).Scan(
			&current.ExpenseID, &nodeID, &current.Purpose, &contour, &current.OriginalAmountMinor, &current.OriginalCurrency,
			&current.FXRateMicros, &current.AmountTrafficMinor, &current.PeriodStart, &current.PeriodEnd, &plannedChange, &status, &current.Version)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if current.Version != expectedVersion {
			return ErrVersionConflict
		}
		current.NodeID, current.PlannedChange = nodeID.String, plannedChange.String
		current.Contour, current.Status = Contour(contour), ExpenseStatus(status)
		if patch.Purpose != nil {
			current.Purpose = *patch.Purpose
		}
		if patch.Contour != nil {
			current.Contour = *patch.Contour
		}
		if patch.OriginalAmountMinor != nil {
			current.OriginalAmountMinor = *patch.OriginalAmountMinor
		}
		if patch.OriginalCurrency != nil {
			current.OriginalCurrency = *patch.OriginalCurrency
		}
		if patch.FXRateMicros != nil {
			current.FXRateMicros = *patch.FXRateMicros
		}
		if patch.PeriodStart != nil {
			current.PeriodStart = *patch.PeriodStart
		}
		if patch.PeriodEnd != nil {
			current.PeriodEnd = *patch.PeriodEnd
		}
		if patch.PlannedChange != nil {
			current.PlannedChange = *patch.PlannedChange
		}
		if patch.Status != nil {
			current.Status = *patch.Status
		}
		if !validExpense(current) {
			return ErrInvalid
		}
		amount, err := ConvertMinor(current.OriginalAmountMinor, current.FXRateMicros)
		if err != nil {
			return err
		}
		current.AmountTrafficMinor = amount
		current.Version++
		_, err = conn.ExecContext(ctx, `UPDATE expenses SET node_id=?,purpose=?,contour=?,original_amount_minor=?,original_currency=?,
 fx_rate_micros=?,amount_traffic_minor=?,period_start=?,period_end=?,planned_change=?,status=?,version=?,updated_at=?
 WHERE expense_id=? AND version=?`, nullable(current.NodeID), current.Purpose, string(current.Contour), current.OriginalAmountMinor,
			current.OriginalCurrency, current.FXRateMicros, current.AmountTrafficMinor, current.PeriodStart, current.PeriodEnd,
			nullable(current.PlannedChange), string(current.Status), current.Version, now, expenseID, expectedVersion)
		if err != nil {
			return err
		}
		raw, _ := json.Marshal(current)
		if err := saveOperation(ctx, conn, operationID, hash, "expense.update", expenseID, string(raw), now); err != nil {
			return err
		}
		if err := writeAudit(ctx, conn, operationID, actor, "expense.update", expenseID, "ok", patch, now); err != nil {
			return err
		}
		out = current
		return nil
	})
	return out, err
}

func (s *Service) ListExpenses(ctx context.Context) ([]Expense, error) {
	rows, err := s.store.db.QueryContext(ctx, `SELECT expense_id,node_id,purpose,contour,original_amount_minor,original_currency,
 fx_rate_micros,amount_traffic_minor,period_start,period_end,planned_change,status,version FROM expenses ORDER BY expense_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Expense, 0)
	for rows.Next() {
		var e Expense
		var nodeID, plannedChange sql.NullString
		var contour, status string
		if err := rows.Scan(&e.ExpenseID, &nodeID, &e.Purpose, &contour, &e.OriginalAmountMinor, &e.OriginalCurrency,
			&e.FXRateMicros, &e.AmountTrafficMinor, &e.PeriodStart, &e.PeriodEnd, &plannedChange, &status, &e.Version); err != nil {
			return nil, err
		}
		e.NodeID, e.PlannedChange, e.Contour, e.Status = nodeID.String, plannedChange.String, Contour(contour), ExpenseStatus(status)
		out = append(out, e)
	}
	return out, rows.Err()
}

func scanLedger(row interface{ Scan(...any) error }) (LedgerEntry, error) {
	var e LedgerEntry
	err := row.Scan(&e.EntryID, &e.AccountID, &e.PeriodID, &e.Kind, &e.AmountMinor, &e.Currency,
		&e.OperationID, &e.ActorID, &e.Reason, &e.PaymentMethod, &e.ExternalReference, &e.PaidAt, &e.CreatedAt)
	return e, err
}

func addBalance(ctx context.Context, q execQuerier, accountID string, amountMinor int64, now string) (int64, error) {
	_, err := q.ExecContext(ctx, `INSERT INTO account_balances(account_id,balance_minor,version,updated_at)
 VALUES(?,?,1,?)
 ON CONFLICT(account_id) DO UPDATE SET balance_minor=account_balances.balance_minor+excluded.balance_minor,
 version=account_balances.version+1,updated_at=excluded.updated_at`, accountID, amountMinor, now)
	if err != nil {
		return 0, err
	}
	var balance int64
	err = q.QueryRowContext(ctx, `SELECT balance_minor FROM account_balances WHERE account_id=?`, accountID).Scan(&balance)
	return balance, err
}

func (s *Service) RegisterTopUp(ctx context.Context, operationID, actor string, req TopUpRequest) (LedgerEntry, bool, error) {
	if operationID == "" || actor == "" || req.AccountID == "" || req.AmountMinor <= 0 ||
		req.PaidAt == "" || req.PaymentMethod == "" || req.ExternalReference == "" {
		return LedgerEntry{}, false, ErrInvalid
	}
	hash := payloadHash(struct {
		Op  string       `json:"operation_id"`
		Req TopUpRequest `json:"request"`
	}{operationID, req})
	now := time.Now().UTC().Format(time.RFC3339)
	var out LedgerEntry
	var created bool
	err := s.store.withImmediate(ctx, func(conn *sql.Conn) error {
		existing, err := scanLedger(conn.QueryRowContext(ctx, `SELECT entry_id,account_id,COALESCE(period_id,''),kind,amount_minor,currency,
 operation_id,actor_id,COALESCE(reason,''),COALESCE(payment_method,''),COALESCE(external_reference,''),COALESCE(paid_at,''),created_at
 FROM ledger_entries WHERE operation_id=?`, operationID))
		if err == nil {
			if existing.Kind != "topup" || existing.AccountID != req.AccountID || existing.AmountMinor != req.AmountMinor ||
				existing.PaymentMethod != req.PaymentMethod || existing.ExternalReference != req.ExternalReference ||
				existing.PaidAt != req.PaidAt || existing.Reason != req.Note {
				return ErrOperationConflict
			}
			out = existing
			return nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		entryID, err := uuid.NewRandom()
		if err != nil {
			return err
		}
		out = LedgerEntry{
			EntryID: entryID.String(), AccountID: req.AccountID, Kind: "topup", AmountMinor: req.AmountMinor,
			Currency: "TRAFFIC", OperationID: operationID, ActorID: actor, Reason: req.Note,
			PaymentMethod: req.PaymentMethod, ExternalReference: req.ExternalReference, PaidAt: req.PaidAt, CreatedAt: now,
		}
		_, err = conn.ExecContext(ctx, `INSERT INTO ledger_entries(entry_id,account_id,period_id,kind,amount_minor,currency,
 operation_id,actor_id,reason,payment_method,external_reference,paid_at,created_at)
 VALUES(?,?,NULL,'topup',?,'TRAFFIC',?,?,?,?,?,?,?)`, out.EntryID, out.AccountID, out.AmountMinor, operationID, actor,
			nullStringValue(out.Reason), out.PaymentMethod, out.ExternalReference, out.PaidAt, out.CreatedAt)
		if err != nil {
			return err
		}
		if _, err := addBalance(ctx, conn, out.AccountID, out.AmountMinor, now); err != nil {
			return err
		}
		raw, _ := json.Marshal(out)
		if err := saveOperation(ctx, conn, operationID, hash, "topup.create", out.EntryID, string(raw), now); err != nil {
			return err
		}
		if err := writeAudit(ctx, conn, operationID, actor, "topup.create", out.EntryID, "ok", req, now); err != nil {
			return err
		}
		created = true
		return nil
	})
	return out, created, err
}

func nullStringValue(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func (s *Service) RegisterAdjustment(ctx context.Context, operationID, actor string, req AdjustmentRequest) (LedgerEntry, bool, error) {
	if operationID == "" || actor == "" || req.AccountID == "" || req.AmountMinor == 0 || req.Reason == "" {
		return LedgerEntry{}, false, ErrInvalid
	}
	hash := payloadHash(struct {
		Op  string            `json:"operation_id"`
		Req AdjustmentRequest `json:"request"`
	}{operationID, req})
	now := time.Now().UTC().Format(time.RFC3339)
	var out LedgerEntry
	var created bool
	err := s.store.withImmediate(ctx, func(conn *sql.Conn) error {
		existing, err := scanLedger(conn.QueryRowContext(ctx, `SELECT entry_id,account_id,COALESCE(period_id,''),kind,amount_minor,currency,
 operation_id,actor_id,COALESCE(reason,''),COALESCE(payment_method,''),COALESCE(external_reference,''),COALESCE(paid_at,''),created_at
 FROM ledger_entries WHERE operation_id=?`, operationID))
		if err == nil {
			if existing.Kind != "adjustment" || existing.AccountID != req.AccountID || existing.AmountMinor != req.AmountMinor ||
				existing.PeriodID != req.PeriodID || existing.Reason != req.Reason || existing.ExternalReference != req.ExternalReference {
				return ErrOperationConflict
			}
			out = existing
			return nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		entryID, err := uuid.NewRandom()
		if err != nil {
			return err
		}
		out = LedgerEntry{
			EntryID: entryID.String(), AccountID: req.AccountID, PeriodID: req.PeriodID, Kind: "adjustment",
			AmountMinor: req.AmountMinor, Currency: "TRAFFIC", OperationID: operationID, ActorID: actor,
			Reason: req.Reason, ExternalReference: req.ExternalReference, CreatedAt: now,
		}
		_, err = conn.ExecContext(ctx, `INSERT INTO ledger_entries(entry_id,account_id,period_id,kind,amount_minor,currency,
 operation_id,actor_id,reason,external_reference,created_at)
 VALUES(?,?,?,'adjustment',?,'TRAFFIC',?,?,?,?,?)`, out.EntryID, out.AccountID, nullStringValue(out.PeriodID),
			out.AmountMinor, operationID, actor, out.Reason, nullStringValue(out.ExternalReference), out.CreatedAt)
		if err != nil {
			return err
		}
		if _, err := addBalance(ctx, conn, out.AccountID, out.AmountMinor, now); err != nil {
			return err
		}
		raw, _ := json.Marshal(out)
		if err := saveOperation(ctx, conn, operationID, hash, "adjustment.create", out.EntryID, string(raw), now); err != nil {
			return err
		}
		if err := writeAudit(ctx, conn, operationID, actor, "adjustment.create", out.EntryID, "ok", req, now); err != nil {
			return err
		}
		created = true
		return nil
	})
	return out, created, err
}

func (s *Service) AdminLedger(ctx context.Context, accountID, periodID string, cursor, limit int) ([]LedgerEntry, error) {
	return s.Ledger(ctx, accountID, periodID, cursor, limit)
}

func (s *Service) Fund(ctx context.Context, periodID string) (FundView, error) {
	query := `SELECT fund_entry_id,period_id,kind,amount_minor,balance_minor_after,COALESCE(operation_id,''),COALESCE(reason,''),created_at FROM fund_entries`
	args := []any{}
	if periodID != "" {
		query += ` WHERE period_id=?`
		args = append(args, periodID)
	}
	query += ` ORDER BY rowid`
	rows, err := s.store.db.QueryContext(ctx, query, args...)
	if err != nil {
		return FundView{}, err
	}
	defer rows.Close()
	view := FundView{PeriodID: periodID, Entries: make([]FundEntry, 0)}
	for rows.Next() {
		var e FundEntry
		if err := rows.Scan(&e.FundEntryID, &e.PeriodID, &e.Kind, &e.AmountMinor, &e.BalanceAfter, &e.OperationID, &e.Reason, &e.CreatedAt); err != nil {
			return FundView{}, err
		}
		view.Entries = append(view.Entries, e)
		view.BalanceMinor = e.BalanceAfter
	}
	return view, rows.Err()
}

func (s *Service) Debts(ctx context.Context) ([]DebtView, error) {
	rows, err := s.store.db.QueryContext(ctx, `SELECT account_id,balance_minor FROM account_balances WHERE balance_minor<0 ORDER BY account_id`)
	if err != nil {
		return nil, err
	}
	out := make([]DebtView, 0)
	for rows.Next() {
		var d DebtView
		if err := rows.Scan(&d.AccountID, &d.BalanceMinor); err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, d)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	for i := range out {
		notices, err := s.notices(ctx, out[i].AccountID)
		if err != nil {
			return nil, err
		}
		out[i].Notices = notices
	}
	return out, nil
}

func (s *Service) notices(ctx context.Context, accountID string) ([]DebtNotice, error) {
	rows, err := s.store.db.QueryContext(ctx, `SELECT notice_id,account_id,period_id,balance_minor,status,created_at,COALESCE(acknowledged_by,''),COALESCE(acknowledged_at,'')
 FROM debt_notices WHERE account_id=? ORDER BY created_at,notice_id`, accountID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]DebtNotice, 0)
	for rows.Next() {
		var n DebtNotice
		if err := rows.Scan(&n.NoticeID, &n.AccountID, &n.PeriodID, &n.BalanceMinor, &n.Status, &n.CreatedAt, &n.AcknowledgedBy, &n.AcknowledgedAt); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

func (s *Service) AcknowledgeDebtNotice(ctx context.Context, operationID, noticeID, actor string) (DebtNotice, error) {
	if operationID == "" || noticeID == "" || actor == "" {
		return DebtNotice{}, ErrInvalid
	}
	now := time.Now().UTC().Format(time.RFC3339)
	var out DebtNotice
	err := s.store.withImmediate(ctx, func(conn *sql.Conn) error {
		err := conn.QueryRowContext(ctx, `SELECT notice_id,account_id,period_id,balance_minor,status,created_at,COALESCE(acknowledged_by,''),COALESCE(acknowledged_at,'')
 FROM debt_notices WHERE notice_id=?`, noticeID).Scan(&out.NoticeID, &out.AccountID, &out.PeriodID, &out.BalanceMinor, &out.Status, &out.CreatedAt, &out.AcknowledgedBy, &out.AcknowledgedAt)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if out.Status == "acknowledged" {
			return nil
		}
		if _, err := conn.ExecContext(ctx, `UPDATE debt_notices SET status='acknowledged',acknowledged_by=?,acknowledged_at=? WHERE notice_id=?`, actor, now, noticeID); err != nil {
			return err
		}
		out.Status, out.AcknowledgedBy, out.AcknowledgedAt = "acknowledged", actor, now
		return writeAudit(ctx, conn, operationID, actor, "debt_notice.ack", noticeID, "ok", nil, now)
	})
	return out, err
}

func (s *Service) AuditEvents(ctx context.Context, resourceID string) ([]AuditEvent, error) {
	query := `SELECT sequence,at,operation_id,actor_id,action,resource_id,outcome,COALESCE(details_json,'') FROM billing_audit`
	args := []any{}
	if resourceID != "" {
		query += ` WHERE resource_id=?`
		args = append(args, resourceID)
	}
	query += ` ORDER BY sequence`
	rows, err := s.store.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]AuditEvent, 0)
	for rows.Next() {
		var e AuditEvent
		if err := rows.Scan(&e.Sequence, &e.At, &e.OperationID, &e.ActorID, &e.Action, &e.ResourceID, &e.Outcome, &e.DetailsJSON); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
