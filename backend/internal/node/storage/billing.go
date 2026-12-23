package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/OstKost/avari-cluster/backend/internal/node/opstore"
)

var (
	ErrBillingInvalid    = errors.New("invalid billing request")
	ErrBillingConflict   = errors.New("billing operation conflict")
	ErrBillingNotFound   = errors.New("billing payment not found")
	ErrBillingNotPending = errors.New("billing payment is not pending")
	ErrBillingPending    = errors.New("billing payment already pending")
)

const (
	BillingStatusPaid    = "paid"
	BillingStatusDue     = "due"
	BillingStatusPending = "pending"
	BillingStatusSnoozed = "snoozed"

	BillingPaymentPending   = "pending"
	BillingPaymentConfirmed = "confirmed"
	BillingPaymentRejected  = "rejected"

	BillingSourceUser  = "user"
	BillingSourceAdmin = "admin"

	DefaultBillingCurrency        = "RUB"
	DefaultBillingAmountKopecks   = int64(20000)
	DefaultBillingPeriodDays      = 30
	MaxBillingAmountKopecks       = int64(100_000_000)
	MaxBillingPeriodDays          = 365
	MaxBillingSnoozeDays          = 30
	MaxBillingNoteRunes           = 1000
	MaxBillingReasonRunes         = 500
	MaxBillingRequisitesFieldSize = 200
)

// billingSchema is the Node-local durable ledger migration (schema version 10).
// Money is stored only as integer minor units (kopecks). All tables live in the
// Node operations.db alongside the profile runtime state and are covered by the
// existing Node backup/quarantine path.
const billingSchema = `
CREATE TABLE IF NOT EXISTS billing_settings (
  id INTEGER PRIMARY KEY CHECK(id=1),
  owner_node_id TEXT NOT NULL,
  currency TEXT NOT NULL CHECK(length(currency)=3 AND currency GLOB '[A-Z][A-Z][A-Z]'),
  recommended_amount_kopecks INTEGER NOT NULL CHECK(recommended_amount_kopecks > 0 AND recommended_amount_kopecks <= 100000000),
  period_days INTEGER NOT NULL CHECK(period_days > 0 AND period_days <= 365),
  sbp_phone TEXT NOT NULL DEFAULT '',
  sbp_bank TEXT NOT NULL DEFAULT '',
  payment_note TEXT NOT NULL DEFAULT '',
  updated_at INTEGER NOT NULL,
  updated_by TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS billing_payments (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  operation_id TEXT NOT NULL UNIQUE,
  actor_id TEXT NOT NULL,
  submitted_by TEXT NOT NULL,
  source TEXT NOT NULL CHECK(source IN ('user','admin')),
  amount_kopecks INTEGER NOT NULL CHECK(amount_kopecks > 0 AND amount_kopecks <= 100000000),
  currency TEXT NOT NULL CHECK(length(currency)=3),
  period_days INTEGER NOT NULL CHECK(period_days > 0 AND period_days <= 365),
  status TEXT NOT NULL CHECK(status IN ('pending','confirmed','rejected')),
  note TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL,
  reviewed_at INTEGER,
  reviewed_by TEXT NOT NULL DEFAULT '',
  rejection_reason TEXT NOT NULL DEFAULT '',
  period_start INTEGER,
  period_end INTEGER,
  owner_node_id TEXT NOT NULL,
  CHECK (
    (status='pending' AND reviewed_at IS NULL AND reviewed_by='' AND rejection_reason='' AND period_start IS NULL AND period_end IS NULL) OR
    (status='confirmed' AND reviewed_at IS NOT NULL AND reviewed_by!='' AND rejection_reason='' AND period_start IS NOT NULL AND period_end IS NOT NULL AND period_end > period_start) OR
    (status='rejected' AND reviewed_at IS NOT NULL AND reviewed_by!='' AND rejection_reason!='' AND period_start IS NULL AND period_end IS NULL)
  )
);
CREATE INDEX IF NOT EXISTS billing_payments_actor ON billing_payments(actor_id, id DESC);
CREATE INDEX IF NOT EXISTS billing_payments_status ON billing_payments(status);
CREATE TABLE IF NOT EXISTS billing_user_state (
  actor_id TEXT PRIMARY KEY NOT NULL,
  paid_until INTEGER,
  snoozed_until INTEGER,
  updated_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS billing_operations (
  operation_id TEXT PRIMARY KEY NOT NULL,
  kind TEXT NOT NULL CHECK(kind IN ('payment_submit','payment_review','payment_manual','settings_update','snooze')),
  actor_id TEXT NOT NULL,
  request_digest TEXT NOT NULL,
  payment_id INTEGER,
  created_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS billing_audit (
  sequence INTEGER PRIMARY KEY AUTOINCREMENT,
  at INTEGER NOT NULL,
  actor_id TEXT NOT NULL,
  action TEXT NOT NULL,
  payment_id INTEGER,
  outcome TEXT NOT NULL,
  detail TEXT NOT NULL DEFAULT ''
);
PRAGMA user_version=10;`

type BillingRequisites struct {
	SBPPhone    string `json:"sbp_phone"`
	SBPBank     string `json:"sbp_bank"`
	PaymentNote string `json:"payment_note"`
}

type BillingSettings struct {
	Currency                 string            `json:"currency"`
	RecommendedAmountKopecks int64             `json:"recommended_amount_kopecks"`
	PeriodDays               int               `json:"period_days"`
	Requisites               BillingRequisites `json:"requisites"`
	UpdatedAt                time.Time         `json:"updated_at"`
	UpdatedBy                string            `json:"updated_by"`
}

type BillingSettingsUpdate struct {
	Currency                 string
	RecommendedAmountKopecks int64
	PeriodDays               int
	SBPPhone                 string
	SBPBank                  string
	PaymentNote              string
}

type BillingPayment struct {
	ID              int64      `json:"id"`
	OperationID     string     `json:"operation_id"`
	OwnerID         string     `json:"owner_id"`
	ActorID         string     `json:"actor_id"`
	SubmittedBy     string     `json:"submitted_by"`
	Source          string     `json:"source"`
	AmountKopecks   int64      `json:"amount_kopecks"`
	Currency        string     `json:"currency"`
	PeriodDays      int        `json:"period_days"`
	Status          string     `json:"status"`
	Note            string     `json:"note"`
	CreatedAt       time.Time  `json:"created_at"`
	ReviewedAt      *time.Time `json:"reviewed_at"`
	ReviewedBy      string     `json:"reviewed_by"`
	RejectionReason string     `json:"rejection_reason"`
	PeriodStart     *time.Time `json:"period_start"`
	PeriodEnd       *time.Time `json:"period_end"`
}

type BillingStatus struct {
	OwnerID                  string            `json:"owner_id"`
	ActorID                  string            `json:"actor_id"`
	Status                   string            `json:"status"`
	IsDue                    bool              `json:"is_due"`
	Currency                 string            `json:"currency"`
	RecommendedAmountKopecks int64             `json:"recommended_amount_kopecks"`
	PeriodDays               int               `json:"period_days"`
	NextDueAt                time.Time         `json:"next_due_at"`
	DaysRemaining            int               `json:"days_remaining"`
	LastPaidAt               *time.Time        `json:"last_paid_at"`
	SnoozedUntil             *time.Time        `json:"snoozed_until"`
	Requisites               BillingRequisites `json:"requisites"`
	History                  []BillingPayment  `json:"history"`
	CheckedAt                time.Time         `json:"checked_at"`
}

type BillingAdminSummary struct {
	Balance                  int64  `json:"balance"`
	Currency                 string `json:"currency"`
	Breakdown                []any  `json:"breakdown"`
	CollectedKopecks         int64  `json:"collected_kopecks"`
	PendingCount             int    `json:"pending_count"`
	ConfirmedCount           int    `json:"confirmed_count"`
	RejectedCount            int    `json:"rejected_count"`
	TotalPayments            int    `json:"total_payments"`
	UsersWithPending         int    `json:"users_with_pending"`
	RecommendedAmountKopecks int64  `json:"recommended_amount_kopecks"`
	PeriodDays               int    `json:"period_days"`
}

type BillingAdminOverview struct {
	OwnerID  string              `json:"owner_id"`
	Summary  BillingAdminSummary `json:"summary"`
	Topups   []any               `json:"topups"`
	Payments []BillingPayment    `json:"payments"`
	Settings BillingSettings     `json:"settings"`
}

type BillingAuditEntry struct {
	ID        int64     `json:"id"`
	At        time.Time `json:"at"`
	ActorID   string    `json:"actor_id"`
	Action    string    `json:"action"`
	PaymentID *int64    `json:"payment_id"`
	Outcome   string    `json:"outcome"`
	Detail    string    `json:"detail"`
}

type billingDB interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func billingValidID(id string) bool {
	if len(id) == 0 || len(id) > 128 {
		return false
	}
	for _, c := range id {
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_') {
			return false
		}
	}
	return true
}

func validBillingText(value string, maxRunes int, multiline bool) bool {
	if !utf8.ValidString(value) || utf8.RuneCountInString(value) > maxRunes {
		return false
	}
	for _, r := range value {
		if r == 0 || r == 0x7f {
			return false
		}
		if r < 0x20 && r != '\n' && r != '\t' {
			return false
		}
		if !multiline && (r == '\n' || r == '\t' || r == '\r') {
			return false
		}
	}
	return true
}

func normalizeBillingText(value string) string { return strings.TrimSpace(value) }

func validBillingCurrency(currency string) bool {
	return len(currency) == 3 && currency[0] >= 'A' && currency[0] <= 'Z' &&
		currency[1] >= 'A' && currency[1] <= 'Z' && currency[2] >= 'A' && currency[2] <= 'Z'
}

func billingDigest(kind string, fields ...string) string { return opstore.Digest(kind, fields...) }

func billingTime(sec int64) time.Time { return time.Unix(sec, 0).UTC() }

func billingNullTime(sec sql.NullInt64) *time.Time {
	if !sec.Valid {
		return nil
	}
	t := billingTime(sec.Int64)
	return &t
}

type billingOpRow struct {
	kind, actor, digest string
	paymentID           sql.NullInt64
}

func lookupBillingOperation(ctx context.Context, db billingDB, operationID string) (billingOpRow, bool, error) {
	var row billingOpRow
	err := db.QueryRowContext(ctx, `SELECT kind, actor_id, request_digest, payment_id FROM billing_operations WHERE operation_id=?`, operationID).
		Scan(&row.kind, &row.actor, &row.digest, &row.paymentID)
	if errors.Is(err, sql.ErrNoRows) {
		return billingOpRow{}, false, nil
	}
	if err != nil {
		return billingOpRow{}, false, err
	}
	return row, true, nil
}

func replayBillingOperation(row billingOpRow, kind, actor, digest string) error {
	if _, err := opstore.Replay(opstore.Entry{OperationID: "billing", Kind: row.kind, ActorID: row.actor, Digest: row.digest}, kind, actor, digest); err != nil {
		return ErrBillingConflict
	}
	return nil
}

func ensureBillingSettings(ctx context.Context, db billingDB, ownerNodeID string, now time.Time) (BillingSettings, error) {
	if !billingValidID(ownerNodeID) {
		return BillingSettings{}, ErrBillingInvalid
	}
	if _, err := db.ExecContext(ctx, `INSERT OR IGNORE INTO billing_settings
		(id, owner_node_id, currency, recommended_amount_kopecks, period_days, sbp_phone, sbp_bank, payment_note, updated_at, updated_by)
		VALUES (1, ?, ?, ?, ?, '', '', '', ?, 'system')`,
		ownerNodeID, DefaultBillingCurrency, DefaultBillingAmountKopecks, DefaultBillingPeriodDays, now.UTC().Unix()); err != nil {
		return BillingSettings{}, err
	}
	return readBillingSettings(ctx, db, ownerNodeID)
}

func readBillingSettings(ctx context.Context, db billingDB, ownerNodeID string) (BillingSettings, error) {
	var s BillingSettings
	var owner, phone, bank, note string
	var updated int64
	err := db.QueryRowContext(ctx, `SELECT owner_node_id, currency, recommended_amount_kopecks, period_days, sbp_phone, sbp_bank, payment_note, updated_at, updated_by
		FROM billing_settings WHERE id=1`).Scan(&owner, &s.Currency, &s.RecommendedAmountKopecks, &s.PeriodDays, &phone, &bank, &note, &updated, &s.UpdatedBy)
	if err != nil {
		return BillingSettings{}, err
	}
	if owner != ownerNodeID {
		return BillingSettings{}, fmt.Errorf("billing owner mismatch: %w", ErrBillingInvalid)
	}
	s.Requisites = BillingRequisites{SBPPhone: phone, SBPBank: bank, PaymentNote: note}
	s.UpdatedAt = billingTime(updated)
	return s, nil
}

type billingRowScanner interface {
	Scan(...any) error
}

func scanBillingPayment(row billingRowScanner) (BillingPayment, error) {
	var p BillingPayment
	var created, reviewedAt, periodStart, periodEnd sql.NullInt64
	if err := row.Scan(&p.ID, &p.OperationID, &p.OwnerID, &p.ActorID, &p.SubmittedBy, &p.Source,
		&p.AmountKopecks, &p.Currency, &p.PeriodDays, &p.Status, &p.Note, &created,
		&reviewedAt, &p.ReviewedBy, &p.RejectionReason, &periodStart, &periodEnd); err != nil {
		return BillingPayment{}, err
	}
	p.CreatedAt = billingTime(created.Int64)
	p.ReviewedAt = billingNullTime(reviewedAt)
	p.PeriodStart = billingNullTime(periodStart)
	p.PeriodEnd = billingNullTime(periodEnd)
	return p, nil
}

const billingPaymentColumns = `id,operation_id,owner_node_id,actor_id,submitted_by,source,amount_kopecks,currency,period_days,status,note,created_at,reviewed_at,reviewed_by,rejection_reason,period_start,period_end`

func billingPaymentByIDDB(ctx context.Context, db billingDB, id int64) (BillingPayment, error) {
	if id <= 0 {
		return BillingPayment{}, ErrBillingInvalid
	}
	p, err := scanBillingPayment(db.QueryRowContext(ctx, `SELECT `+billingPaymentColumns+` FROM billing_payments WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return BillingPayment{}, ErrBillingNotFound
	}
	return p, err
}

func listBillingPaymentsByActor(ctx context.Context, db billingDB, actorID string, limit int) ([]BillingPayment, error) {
	rows, err := db.QueryContext(ctx, `SELECT `+billingPaymentColumns+` FROM billing_payments WHERE actor_id=? ORDER BY id DESC LIMIT ?`, actorID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]BillingPayment, 0)
	for rows.Next() {
		p, err := scanBillingPayment(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func listAllBillingPayments(ctx context.Context, db billingDB, limit int) ([]BillingPayment, error) {
	rows, err := db.QueryContext(ctx, `SELECT `+billingPaymentColumns+` FROM billing_payments ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]BillingPayment, 0)
	for rows.Next() {
		p, err := scanBillingPayment(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func recordBillingAudit(ctx context.Context, db billingDB, actorID, action string, paymentID *int64, outcome, detail string, now time.Time) error {
	if len(detail) > 512 || !validBillingText(detail, 512, true) {
		detail = ""
	}
	_, err := db.ExecContext(ctx, `INSERT INTO billing_audit(at,actor_id,action,payment_id,outcome,detail) VALUES(?,?,?,?,?,?)`,
		now.UTC().Unix(), actorID, action, paymentID, outcome, detail)
	return err
}

func insertBillingOperation(ctx context.Context, db billingDB, operationID, kind, actorID, digest string, paymentID *int64, now time.Time) error {
	_, err := db.ExecContext(ctx, `INSERT INTO billing_operations(operation_id,kind,actor_id,request_digest,payment_id,created_at) VALUES(?,?,?,?,?,?)`,
		operationID, kind, actorID, digest, paymentID, now.UTC().Unix())
	return err
}

func billingUserState(ctx context.Context, db billingDB, actorID string) (paidUntil, snoozedUntil sql.NullInt64, err error) {
	err = db.QueryRowContext(ctx, `SELECT paid_until, snoozed_until FROM billing_user_state WHERE actor_id=?`, actorID).Scan(&paidUntil, &snoozedUntil)
	if errors.Is(err, sql.ErrNoRows) {
		return paidUntil, snoozedUntil, nil
	}
	return paidUntil, snoozedUntil, err
}

// BillingSelfStatus returns the payer's own dues state, configured requisites
// and payment history. It never accepts a target actor: ownership comes only
// from the authenticated session actor.
func (s *Store) BillingSelfStatus(ctx context.Context, ownerNodeID, actorID string, now time.Time) (BillingStatus, error) {
	if !billingValidID(ownerNodeID) || !billingValidID(actorID) {
		return BillingStatus{}, ErrBillingInvalid
	}
	now = now.UTC()
	settings, err := ensureBillingSettings(ctx, s.db, ownerNodeID, now)
	if err != nil {
		return BillingStatus{}, err
	}
	paidUntil, snoozedUntil, err := billingUserState(ctx, s.db, actorID)
	if err != nil {
		return BillingStatus{}, err
	}
	history, err := listBillingPaymentsByActor(ctx, s.db, actorID, 200)
	if err != nil {
		return BillingStatus{}, err
	}
	status := BillingStatus{
		OwnerID: ownerNodeID, ActorID: actorID, Currency: settings.Currency,
		RecommendedAmountKopecks: settings.RecommendedAmountKopecks, PeriodDays: settings.PeriodDays,
		Requisites: settings.Requisites, History: history, CheckedAt: now,
	}
	nextDue := now
	if paidUntil.Valid {
		nextDue = billingTime(paidUntil.Int64)
	}
	status.NextDueAt = nextDue
	if nextDue.After(now) {
		secs := nextDue.Unix() - now.Unix()
		status.DaysRemaining = int((secs + 86399) / 86400)
	}
	var snoozed *time.Time
	if snoozedUntil.Valid {
		t := billingTime(snoozedUntil.Int64)
		if t.After(now) {
			snoozed = &t
		}
	}
	status.SnoozedUntil = snoozed
	hasPending := false
	for i := range history {
		p := &history[i]
		if p.Status == BillingPaymentPending {
			hasPending = true
		}
		if p.Status == BillingPaymentConfirmed && status.LastPaidAt == nil {
			if p.ReviewedAt != nil {
				t := *p.ReviewedAt
				status.LastPaidAt = &t
			} else {
				t := p.CreatedAt
				status.LastPaidAt = &t
			}
		}
	}
	switch {
	case hasPending:
		status.Status = BillingStatusPending
	case !nextDue.After(now):
		if snoozed != nil {
			status.Status = BillingStatusSnoozed
		} else {
			status.Status = BillingStatusDue
			status.IsDue = true
		}
	default:
		status.Status = BillingStatusPaid
	}
	return status, nil
}

// BillingSubmitPayment creates a pending user payment confirmation. The same
// operation_id with the same input returns the original record; a different
// input under the same operation_id is a conflict. A second pending payment
// for the same payer is rejected to avoid duplicate manual transfers.
func (s *Store) BillingSubmitPayment(ctx context.Context, ownerNodeID, actorID, operationID string, amountKopecks int64, note string, now time.Time) (BillingPayment, bool, error) {
	if !billingValidID(ownerNodeID) || !billingValidID(actorID) || !billingValidID(operationID) ||
		amountKopecks <= 0 || amountKopecks > MaxBillingAmountKopecks {
		return BillingPayment{}, false, ErrBillingInvalid
	}
	note = normalizeBillingText(note)
	if !validBillingText(note, MaxBillingNoteRunes, true) {
		return BillingPayment{}, false, ErrBillingInvalid
	}
	now = now.UTC()
	digest := billingDigest("payment_submit", actorID, strconv.FormatInt(amountKopecks, 10), note)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return BillingPayment{}, false, err
	}
	defer tx.Rollback()
	if row, ok, err := lookupBillingOperation(ctx, tx, operationID); err != nil {
		return BillingPayment{}, false, err
	} else if ok {
		if err := replayBillingOperation(row, "payment_submit", actorID, digest); err != nil {
			return BillingPayment{}, false, err
		}
		if !row.paymentID.Valid {
			return BillingPayment{}, false, fmt.Errorf("billing operation without payment: %w", ErrBillingConflict)
		}
		p, err := billingPaymentByIDDB(ctx, tx, row.paymentID.Int64)
		return p, false, err
	}
	var pending int64
	err = tx.QueryRowContext(ctx, `SELECT id FROM billing_payments WHERE actor_id=? AND status='pending' LIMIT 1`, actorID).Scan(&pending)
	if err == nil {
		return BillingPayment{}, false, ErrBillingPending
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return BillingPayment{}, false, err
	}
	settings, err := ensureBillingSettings(ctx, tx, ownerNodeID, now)
	if err != nil {
		return BillingPayment{}, false, err
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO billing_payments
		(operation_id,actor_id,submitted_by,source,amount_kopecks,currency,period_days,status,note,created_at,owner_node_id)
		VALUES(?,?,?,?,?,?,?,?,?,?,?)`,
		operationID, actorID, actorID, BillingSourceUser, amountKopecks, settings.Currency, settings.PeriodDays,
		BillingPaymentPending, note, now.Unix(), ownerNodeID)
	if err != nil {
		return BillingPayment{}, false, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return BillingPayment{}, false, err
	}
	if err := insertBillingOperation(ctx, tx, operationID, "payment_submit", actorID, digest, &id, now); err != nil {
		return BillingPayment{}, false, err
	}
	detail := fmt.Sprintf("payment_id=%d amount_kopecks=%d currency=%s period_days=%d", id, amountKopecks, settings.Currency, settings.PeriodDays)
	if err := recordBillingAudit(ctx, tx, actorID, "payment_submitted", &id, "Allowed", detail, now); err != nil {
		return BillingPayment{}, false, err
	}
	if err := tx.Commit(); err != nil {
		return BillingPayment{}, false, err
	}
	p, err := billingPaymentByIDDB(ctx, s.db, id)
	return p, true, err
}

// BillingReviewPayment confirms or rejects a pending payment. Confirmation
// extends the payer's paid_until from max(now, current paid_until) by the
// payment's period_days in one serialized transaction; a payment can be
// reviewed only once. Rejection requires a non-empty reason.
func (s *Store) BillingReviewPayment(ctx context.Context, ownerNodeID, reviewerID string, paymentID int64, operationID, decision, reason string, now time.Time) (BillingPayment, bool, error) {
	if !billingValidID(ownerNodeID) || !billingValidID(reviewerID) || !billingValidID(operationID) || paymentID <= 0 {
		return BillingPayment{}, false, ErrBillingInvalid
	}
	reason = normalizeBillingText(reason)
	if decision != "confirm" && decision != "reject" {
		return BillingPayment{}, false, ErrBillingInvalid
	}
	if decision == "reject" {
		if !validBillingText(reason, MaxBillingReasonRunes, false) || reason == "" {
			return BillingPayment{}, false, ErrBillingInvalid
		}
	} else if reason != "" {
		return BillingPayment{}, false, ErrBillingInvalid
	}
	now = now.UTC()
	digest := billingDigest("payment_review", reviewerID, strconv.FormatInt(paymentID, 10), decision, reason)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return BillingPayment{}, false, err
	}
	defer tx.Rollback()
	if row, ok, err := lookupBillingOperation(ctx, tx, operationID); err != nil {
		return BillingPayment{}, false, err
	} else if ok {
		if err := replayBillingOperation(row, "payment_review", reviewerID, digest); err != nil {
			return BillingPayment{}, false, err
		}
		if !row.paymentID.Valid {
			return BillingPayment{}, false, fmt.Errorf("billing operation without payment: %w", ErrBillingConflict)
		}
		p, err := billingPaymentByIDDB(ctx, tx, row.paymentID.Int64)
		return p, false, err
	}
	payment, err := billingPaymentByIDDB(ctx, tx, paymentID)
	if err != nil {
		return BillingPayment{}, false, err
	}
	if payment.OwnerID != ownerNodeID {
		return BillingPayment{}, false, ErrBillingNotFound
	}
	if payment.Status != BillingPaymentPending {
		return BillingPayment{}, false, ErrBillingNotPending
	}
	var paymentIDArg *int64 = &paymentID
	if decision == "confirm" {
		paidUntil, _, err := billingUserState(ctx, tx, payment.ActorID)
		if err != nil {
			return BillingPayment{}, false, err
		}
		start := now.Unix()
		if paidUntil.Valid && paidUntil.Int64 > start {
			start = paidUntil.Int64
		}
		end := start + int64(payment.PeriodDays)*86400
		res, err := tx.ExecContext(ctx, `UPDATE billing_payments SET status=?, reviewed_at=?, reviewed_by=?, rejection_reason='', period_start=?, period_end=?
			WHERE id=? AND status=?`, BillingPaymentConfirmed, now.Unix(), reviewerID, start, end, paymentID, BillingPaymentPending)
		if err != nil {
			return BillingPayment{}, false, err
		}
		if n, err := res.RowsAffected(); err != nil || n != 1 {
			if err != nil {
				return BillingPayment{}, false, err
			}
			return BillingPayment{}, false, ErrBillingNotPending
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO billing_user_state(actor_id,paid_until,snoozed_until,updated_at) VALUES(?,?,NULL,?)
			ON CONFLICT(actor_id) DO UPDATE SET paid_until=excluded.paid_until, snoozed_until=NULL, updated_at=excluded.updated_at`,
			payment.ActorID, end, now.Unix()); err != nil {
			return BillingPayment{}, false, err
		}
		if err := insertBillingOperation(ctx, tx, operationID, "payment_review", reviewerID, digest, paymentIDArg, now); err != nil {
			return BillingPayment{}, false, err
		}
		detail := fmt.Sprintf("payment_id=%d actor_id=%s decision=confirm period_start=%d period_end=%d", paymentID, payment.ActorID, start, end)
		if err := recordBillingAudit(ctx, tx, reviewerID, "payment_confirmed", paymentIDArg, "Allowed", detail, now); err != nil {
			return BillingPayment{}, false, err
		}
	} else {
		res, err := tx.ExecContext(ctx, `UPDATE billing_payments SET status=?, reviewed_at=?, reviewed_by=?, rejection_reason=?
			WHERE id=? AND status=?`, BillingPaymentRejected, now.Unix(), reviewerID, reason, paymentID, BillingPaymentPending)
		if err != nil {
			return BillingPayment{}, false, err
		}
		if n, err := res.RowsAffected(); err != nil || n != 1 {
			if err != nil {
				return BillingPayment{}, false, err
			}
			return BillingPayment{}, false, ErrBillingNotPending
		}
		if err := insertBillingOperation(ctx, tx, operationID, "payment_review", reviewerID, digest, paymentIDArg, now); err != nil {
			return BillingPayment{}, false, err
		}
		detail := fmt.Sprintf("payment_id=%d actor_id=%s decision=reject reason=%s", paymentID, payment.ActorID, reason)
		if err := recordBillingAudit(ctx, tx, reviewerID, "payment_rejected", paymentIDArg, "Allowed", detail, now); err != nil {
			return BillingPayment{}, false, err
		}
	}
	if err := tx.Commit(); err != nil {
		return BillingPayment{}, false, err
	}
	p, err := billingPaymentByIDDB(ctx, s.db, paymentID)
	return p, true, err
}

// BillingRecordManualPayment records an already confirmed administrative
// payment for targetActorID. It is idempotent by operation_id.
func (s *Store) BillingRecordManualPayment(ctx context.Context, ownerNodeID, adminID, operationID, targetActorID string, amountKopecks int64, note string, periodDays int, now time.Time) (BillingPayment, bool, error) {
	if !billingValidID(ownerNodeID) || !billingValidID(adminID) || !billingValidID(operationID) || !billingValidID(targetActorID) ||
		amountKopecks <= 0 || amountKopecks > MaxBillingAmountKopecks || periodDays < 0 || periodDays > MaxBillingPeriodDays {
		return BillingPayment{}, false, ErrBillingInvalid
	}
	note = normalizeBillingText(note)
	if !validBillingText(note, MaxBillingNoteRunes, true) {
		return BillingPayment{}, false, ErrBillingInvalid
	}
	now = now.UTC()
	digest := billingDigest("payment_manual", adminID, targetActorID, strconv.FormatInt(amountKopecks, 10), note, strconv.Itoa(periodDays))
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return BillingPayment{}, false, err
	}
	defer tx.Rollback()
	if row, ok, err := lookupBillingOperation(ctx, tx, operationID); err != nil {
		return BillingPayment{}, false, err
	} else if ok {
		if err := replayBillingOperation(row, "payment_manual", adminID, digest); err != nil {
			return BillingPayment{}, false, err
		}
		if !row.paymentID.Valid {
			return BillingPayment{}, false, fmt.Errorf("billing operation without payment: %w", ErrBillingConflict)
		}
		p, err := billingPaymentByIDDB(ctx, tx, row.paymentID.Int64)
		return p, false, err
	}
	settings, err := ensureBillingSettings(ctx, tx, ownerNodeID, now)
	if err != nil {
		return BillingPayment{}, false, err
	}
	if periodDays == 0 {
		periodDays = settings.PeriodDays
	}
	paidUntil, _, err := billingUserState(ctx, tx, targetActorID)
	if err != nil {
		return BillingPayment{}, false, err
	}
	start := now.Unix()
	if paidUntil.Valid && paidUntil.Int64 > start {
		start = paidUntil.Int64
	}
	end := start + int64(periodDays)*86400
	res, err := tx.ExecContext(ctx, `INSERT INTO billing_payments
		(operation_id,actor_id,submitted_by,source,amount_kopecks,currency,period_days,status,note,created_at,reviewed_at,reviewed_by,rejection_reason,period_start,period_end,owner_node_id)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,'',?,?,?)`,
		operationID, targetActorID, adminID, BillingSourceAdmin, amountKopecks, settings.Currency, periodDays,
		BillingPaymentConfirmed, note, now.Unix(), now.Unix(), adminID, start, end, ownerNodeID)
	if err != nil {
		return BillingPayment{}, false, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return BillingPayment{}, false, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO billing_user_state(actor_id,paid_until,snoozed_until,updated_at) VALUES(?,?,NULL,?)
		ON CONFLICT(actor_id) DO UPDATE SET paid_until=excluded.paid_until, snoozed_until=NULL, updated_at=excluded.updated_at`,
		targetActorID, end, now.Unix()); err != nil {
		return BillingPayment{}, false, err
	}
	paymentIDArg := id
	if err := insertBillingOperation(ctx, tx, operationID, "payment_manual", adminID, digest, &paymentIDArg, now); err != nil {
		return BillingPayment{}, false, err
	}
	detail := fmt.Sprintf("payment_id=%d actor_id=%s amount_kopecks=%d currency=%s period_days=%d", id, targetActorID, amountKopecks, settings.Currency, periodDays)
	if err := recordBillingAudit(ctx, tx, adminID, "payment_recorded_admin", &paymentIDArg, "Allowed", detail, now); err != nil {
		return BillingPayment{}, false, err
	}
	if err := tx.Commit(); err != nil {
		return BillingPayment{}, false, err
	}
	p, err := billingPaymentByIDDB(ctx, s.db, id)
	return p, true, err
}

// BillingUpdateSettings updates the Node-local payment requisites and pricing.
// It is idempotent by operation_id (retry returns the current settings).
func (s *Store) BillingUpdateSettings(ctx context.Context, ownerNodeID, adminID, operationID string, input BillingSettingsUpdate, now time.Time) (BillingSettings, bool, error) {
	if !billingValidID(ownerNodeID) || !billingValidID(adminID) || !billingValidID(operationID) {
		return BillingSettings{}, false, ErrBillingInvalid
	}
	currency := strings.TrimSpace(input.Currency)
	phone := normalizeBillingText(input.SBPPhone)
	bank := normalizeBillingText(input.SBPBank)
	note := normalizeBillingText(input.PaymentNote)
	if !validBillingCurrency(currency) || input.RecommendedAmountKopecks <= 0 || input.RecommendedAmountKopecks > MaxBillingAmountKopecks ||
		input.PeriodDays <= 0 || input.PeriodDays > MaxBillingPeriodDays ||
		!validBillingText(phone, MaxBillingRequisitesFieldSize, false) || !validBillingText(bank, MaxBillingRequisitesFieldSize, false) ||
		!validBillingText(note, MaxBillingReasonRunes, true) {
		return BillingSettings{}, false, ErrBillingInvalid
	}
	now = now.UTC()
	digest := billingDigest("settings_update", adminID, currency, strconv.FormatInt(input.RecommendedAmountKopecks, 10), strconv.Itoa(input.PeriodDays), phone, bank, note)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return BillingSettings{}, false, err
	}
	defer tx.Rollback()
	if row, ok, err := lookupBillingOperation(ctx, tx, operationID); err != nil {
		return BillingSettings{}, false, err
	} else if ok {
		if err := replayBillingOperation(row, "settings_update", adminID, digest); err != nil {
			return BillingSettings{}, false, err
		}
		settings, err := readBillingSettings(ctx, tx, ownerNodeID)
		return settings, false, err
	}
	if _, err := ensureBillingSettings(ctx, tx, ownerNodeID, now); err != nil {
		return BillingSettings{}, false, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE billing_settings SET currency=?, recommended_amount_kopecks=?, period_days=?, sbp_phone=?, sbp_bank=?, payment_note=?, updated_at=?, updated_by=? WHERE id=1`,
		currency, input.RecommendedAmountKopecks, input.PeriodDays, phone, bank, note, now.Unix(), adminID); err != nil {
		return BillingSettings{}, false, err
	}
	if err := insertBillingOperation(ctx, tx, operationID, "settings_update", adminID, digest, nil, now); err != nil {
		return BillingSettings{}, false, err
	}
	if err := recordBillingAudit(ctx, tx, adminID, "settings_updated", nil, "Allowed",
		"fields=currency,recommended_amount_kopecks,period_days,sbp_phone,sbp_bank,payment_note", now); err != nil {
		return BillingSettings{}, false, err
	}
	if err := tx.Commit(); err != nil {
		return BillingSettings{}, false, err
	}
	settings, err := readBillingSettings(ctx, s.db, ownerNodeID)
	return settings, true, err
}

// BillingSnooze postpones the dues reminder for the session actor. It is
// idempotent by operation_id and returns the refreshed status.
func (s *Store) BillingSnooze(ctx context.Context, ownerNodeID, actorID, operationID string, days int, now time.Time) (BillingStatus, bool, error) {
	if !billingValidID(ownerNodeID) || !billingValidID(actorID) || !billingValidID(operationID) || days < 1 || days > MaxBillingSnoozeDays {
		return BillingStatus{}, false, ErrBillingInvalid
	}
	now = now.UTC()
	digest := billingDigest("snooze", actorID, strconv.Itoa(days))
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return BillingStatus{}, false, err
	}
	created := false
	if row, ok, err := lookupBillingOperation(ctx, tx, operationID); err != nil {
		tx.Rollback()
		return BillingStatus{}, false, err
	} else if ok {
		if err := replayBillingOperation(row, "snooze", actorID, digest); err != nil {
			tx.Rollback()
			return BillingStatus{}, false, err
		}
	} else {
		if _, err := ensureBillingSettings(ctx, tx, ownerNodeID, now); err != nil {
			tx.Rollback()
			return BillingStatus{}, false, err
		}
		until := now.Unix() + int64(days)*86400
		if _, err := tx.ExecContext(ctx, `INSERT INTO billing_user_state(actor_id,paid_until,snoozed_until,updated_at) VALUES(?,NULL,?,?)
			ON CONFLICT(actor_id) DO UPDATE SET snoozed_until=excluded.snoozed_until, updated_at=excluded.updated_at`,
			actorID, until, now.Unix()); err != nil {
			tx.Rollback()
			return BillingStatus{}, false, err
		}
		if err := insertBillingOperation(ctx, tx, operationID, "snooze", actorID, digest, nil, now); err != nil {
			tx.Rollback()
			return BillingStatus{}, false, err
		}
		if err := recordBillingAudit(ctx, tx, actorID, "reminder_snoozed", nil, "Allowed", fmt.Sprintf("days=%d", days), now); err != nil {
			tx.Rollback()
			return BillingStatus{}, false, err
		}
		if err := tx.Commit(); err != nil {
			return BillingStatus{}, false, err
		}
		created = true
	}
	if !created {
		tx.Rollback()
	}
	status, err := s.BillingSelfStatus(ctx, ownerNodeID, actorID, now)
	return status, created, err
}

// BillingPaymentByID returns one payment record. The HTTP layer enforces
// ownership (a user may read only their own payment; admins may read any).
func (s *Store) BillingPaymentByID(ctx context.Context, id int64) (BillingPayment, error) {
	return billingPaymentByIDDB(ctx, s.db, id)
}

// BillingAdminOverview returns all Node-local payments, counters and settings.
func (s *Store) BillingAdminOverview(ctx context.Context, ownerNodeID string, now time.Time) (BillingAdminOverview, error) {
	if !billingValidID(ownerNodeID) {
		return BillingAdminOverview{}, ErrBillingInvalid
	}
	now = now.UTC()
	settings, err := ensureBillingSettings(ctx, s.db, ownerNodeID, now)
	if err != nil {
		return BillingAdminOverview{}, err
	}
	payments, err := listAllBillingPayments(ctx, s.db, 500)
	if err != nil {
		return BillingAdminOverview{}, err
	}
	summary := BillingAdminSummary{
		Balance: 0, Currency: settings.Currency, Breakdown: []any{},
		RecommendedAmountKopecks: settings.RecommendedAmountKopecks, PeriodDays: settings.PeriodDays,
	}
	for _, p := range payments {
		summary.TotalPayments++
		switch p.Status {
		case BillingPaymentPending:
			summary.PendingCount++
		case BillingPaymentConfirmed:
			summary.ConfirmedCount++
			summary.CollectedKopecks += p.AmountKopecks
		case BillingPaymentRejected:
			summary.RejectedCount++
		}
	}
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(DISTINCT actor_id) FROM billing_payments WHERE status='pending'`).Scan(&summary.UsersWithPending); err != nil {
		return BillingAdminOverview{}, err
	}
	return BillingAdminOverview{
		OwnerID: ownerNodeID, Summary: summary, Topups: []any{}, Payments: payments, Settings: settings,
	}, nil
}

// BillingAudit returns Node-local billing audit events ordered by sequence.
func (s *Store) BillingAudit(ctx context.Context, after int64, limit int) ([]BillingAuditEntry, error) {
	if after < 0 || limit < 1 || limit > 500 {
		return nil, ErrBillingInvalid
	}
	rows, err := s.db.QueryContext(ctx, `SELECT sequence,at,actor_id,action,payment_id,outcome,detail FROM billing_audit WHERE sequence>? ORDER BY sequence LIMIT ?`, after, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	entries := make([]BillingAuditEntry, 0)
	for rows.Next() {
		var e BillingAuditEntry
		var at int64
		var paymentID sql.NullInt64
		if err := rows.Scan(&e.ID, &at, &e.ActorID, &e.Action, &paymentID, &e.Outcome, &e.Detail); err != nil {
			return nil, err
		}
		e.At = billingTime(at)
		if paymentID.Valid {
			id := paymentID.Int64
			e.PaymentID = &id
		}
		entries = append(entries, e)
	}
	return entries, rows.Err()
}
