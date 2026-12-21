// Package billing implements the M20 Billing domain core and storage contract
// from ADR-032 and design-system/billing-model.md.
package billing

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

var (
	ErrInvalid           = errors.New("invalid billing input")
	ErrBudgetMismatch    = errors.New("billing charge total differs from budget")
	ErrNotFound          = errors.New("billing record not found")
	ErrVersionConflict   = errors.New("billing version conflict")
	ErrOperationConflict = errors.New("billing operation conflict")
	ErrPeriodIncomplete  = errors.New("billing period is incomplete")
	ErrPeriodClosed      = errors.New("billing period is already closed")
)

type Store struct{ db *sql.DB }

const schema = `
CREATE TABLE IF NOT EXISTS billing_parameters (
  period_id TEXT PRIMARY KEY NOT NULL,
  reserve_rate_bp INTEGER NOT NULL CHECK (reserve_rate_bp >= 0),
  model_version TEXT NOT NULL,
  forecast_weights_json TEXT NOT NULL,
  fx_rub_per_traffic_micros INTEGER NOT NULL CHECK (fx_rub_per_traffic_micros > 0),
  debt_notice_days INTEGER NOT NULL CHECK (debt_notice_days > 0),
  version INTEGER NOT NULL CHECK (version >= 1),
  created_at TEXT NOT NULL,
  created_by TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS expenses (
  expense_id TEXT PRIMARY KEY NOT NULL,
  node_id TEXT,
  purpose TEXT NOT NULL,
  contour TEXT NOT NULL CHECK (contour IN ('shared','exclusive')),
  original_amount_minor INTEGER NOT NULL CHECK (original_amount_minor >= 0),
  original_currency TEXT NOT NULL,
  fx_rate_micros INTEGER NOT NULL CHECK (fx_rate_micros > 0),
  amount_traffic_minor INTEGER NOT NULL CHECK (amount_traffic_minor >= 0),
  period_start TEXT NOT NULL,
  period_end TEXT NOT NULL,
  planned_change TEXT,
  status TEXT NOT NULL CHECK (status IN ('active','planned','completed')),
  version INTEGER NOT NULL CHECK (version >= 1),
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS billing_periods (
  period_id TEXT PRIMARY KEY NOT NULL,
  status TEXT NOT NULL CHECK (status IN ('open','closed')),
  budget_minor INTEGER NOT NULL DEFAULT 0 CHECK (budget_minor >= 0),
  params_version INTEGER NOT NULL,
  closed_at TEXT,
  closed_by TEXT,
  close_operation_id TEXT UNIQUE,
  version INTEGER NOT NULL CHECK (version >= 1)
);

CREATE TABLE IF NOT EXISTS ledger_entries (
  entry_id TEXT PRIMARY KEY NOT NULL,
  account_id TEXT NOT NULL,
  period_id TEXT,
  kind TEXT NOT NULL CHECK (kind IN ('topup','charge','adjustment','refund')),
  amount_minor INTEGER NOT NULL,
  currency TEXT NOT NULL DEFAULT 'TRAFFIC' CHECK (currency = 'TRAFFIC'),
  operation_id TEXT NOT NULL UNIQUE,
  actor_id TEXT NOT NULL,
  reason TEXT,
  payment_method TEXT,
  external_reference TEXT,
  paid_at TEXT,
  created_at TEXT NOT NULL
);
CREATE UNIQUE INDEX IF NOT EXISTS ledger_one_charge_per_account_period
  ON ledger_entries(account_id, period_id) WHERE kind = 'charge';
CREATE TRIGGER IF NOT EXISTS ledger_entries_no_update
BEFORE UPDATE ON ledger_entries
BEGIN
  SELECT RAISE(ABORT, 'ledger entries are immutable');
END;
CREATE TRIGGER IF NOT EXISTS ledger_entries_no_delete
BEFORE DELETE ON ledger_entries
BEGIN
  SELECT RAISE(ABORT, 'ledger entries are immutable');
END;

CREATE TABLE IF NOT EXISTS period_charges (
  period_id TEXT NOT NULL,
  account_id TEXT NOT NULL,
  charge_minor INTEGER NOT NULL CHECK (charge_minor >= 0),
  components_micros_json TEXT NOT NULL,
  inputs_json TEXT NOT NULL,
  rounding_adjustment_minor INTEGER NOT NULL,
  PRIMARY KEY (period_id, account_id)
);
CREATE TRIGGER IF NOT EXISTS period_charges_no_update
BEFORE UPDATE ON period_charges
BEGIN
  SELECT RAISE(ABORT, 'period charges are immutable');
END;
CREATE TRIGGER IF NOT EXISTS period_charges_no_delete
BEFORE DELETE ON period_charges
BEGIN
  SELECT RAISE(ABORT, 'period charges are immutable');
END;

CREATE TABLE IF NOT EXISTS fund_entries (
  fund_entry_id TEXT PRIMARY KEY NOT NULL,
  period_id TEXT NOT NULL,
  kind TEXT NOT NULL CHECK (kind IN ('reserve','deficit_cover','rounding','uncollected','adjustment')),
  amount_minor INTEGER NOT NULL,
  balance_minor_after INTEGER NOT NULL,
  operation_id TEXT,
  reason TEXT,
  created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS account_balances (
  account_id TEXT PRIMARY KEY NOT NULL,
  balance_minor INTEGER NOT NULL,
  version INTEGER NOT NULL CHECK (version >= 1),
  updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS debt_notices (
  notice_id TEXT PRIMARY KEY NOT NULL,
  account_id TEXT NOT NULL,
  period_id TEXT NOT NULL,
  balance_minor INTEGER NOT NULL,
  status TEXT NOT NULL CHECK (status IN ('open','acknowledged')),
  created_at TEXT NOT NULL,
  acknowledged_by TEXT,
  acknowledged_at TEXT
);

CREATE TABLE IF NOT EXISTS billing_operations (
  operation_id TEXT PRIMARY KEY NOT NULL,
  payload_hash TEXT NOT NULL,
  kind TEXT NOT NULL,
  resource_id TEXT NOT NULL,
  result_json TEXT NOT NULL,
  created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS billing_audit (
  sequence INTEGER PRIMARY KEY AUTOINCREMENT,
  at TEXT NOT NULL,
  operation_id TEXT NOT NULL,
  actor_id TEXT NOT NULL,
  action TEXT NOT NULL,
  resource_id TEXT NOT NULL,
  outcome TEXT NOT NULL,
  details_json TEXT
);
`

// Open applies the idempotent M20 schema without touching v1 tables.
func Open(ctx context.Context, db *sql.DB) (*Store, error) {
	if db == nil {
		return nil, ErrInvalid
	}
	if _, err := db.ExecContext(ctx, schema); err != nil {
		return nil, fmt.Errorf("billing schema: %w", err)
	}
	return &Store{db: db}, nil
}
