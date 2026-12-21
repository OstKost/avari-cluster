// Package importusers implements E08-S09: synthetic Avari Keys user import
// with a strict field whitelist, dry-run, conflict reporting/resolution,
// account binding and new profile issuance. Profiles, credentials and old
// rights are never part of the transferable data.
package importusers

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/OstKost/avari-cluster/backend/internal/node/auth/accounts"
	"github.com/OstKost/avari-cluster/backend/internal/node/catalog"
)

var (
	ErrInvalid  = errors.New("invalid import input")
	ErrConflict = errors.New("import conflicts require resolution")
)

const DefaultSource = "avari-keys"

var loginPattern = regexp.MustCompile(`^[A-Za-z0-9_.@-]{1,128}$`)

type Row struct {
	Source         string
	LegacyID       string
	Name           string
	Login          string
	TelegramUserID int64
	InvalidReason  string
}

type RowStatus string

const (
	StatusNew       RowStatus = "New"
	StatusExisting  RowStatus = "Existing"
	StatusDuplicate RowStatus = "Duplicate"
	StatusConflict  RowStatus = "Conflict"
	StatusInvalid   RowStatus = "Invalid"
)

type ReportRow struct {
	Source        string    `json:"source"`
	LegacyID      string    `json:"legacy_id"`
	Name          string    `json:"name"`
	Status        RowStatus `json:"status"`
	Reason        string    `json:"reason,omitempty"`
	CatalogUserID string    `json:"catalog_user_id,omitempty"`
	ProfileID     string    `json:"profile_id,omitempty"`
	AccountBound  bool      `json:"account_bound"`
}

type Report struct {
	Epoch   int64             `json:"catalog_epoch"`
	Counts  map[RowStatus]int `json:"counts"`
	Rows    []ReportRow       `json:"rows"`
	Applied bool              `json:"applied"`
}

type ApplyOptions struct {
	SkipInvalid            bool
	KeepExistingOnConflict bool
	IssueProfile           bool
}

type Catalog interface {
	Import(context.Context, int64, catalog.Import) (catalog.User, error)
	LookupImport(context.Context, string, string) (catalog.ImportLookup, bool, error)
}

type ProfileResult struct {
	ProfileID   string
	OperationID string
	Status      string
}

type ProfileIssuer interface {
	IssueProfile(ctx context.Context, actorID, profileID, operationID, protocol string) (ProfileResult, error)
}

type Service struct {
	Catalog  Catalog
	Accounts *accounts.Store
	Store    *Store
	Issuer   ProfileIssuer
	Protocol string
	Now      func() time.Time
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

var allowedFields = map[string]bool{
	"source": true, "legacy_user_id": true, "name": true, "login": true, "telegram_user_id": true,
}

// ParseExport decodes a synthetic Avari Keys export. Each row is an object
// with only whitelisted fields; any extra field (profiles, credentials, old
// rights, tokens, etc.) marks the row invalid and is never imported.
func ParseExport(data []byte) ([]Row, error) {
	if len(data) == 0 || len(data) > 4<<20 {
		return nil, ErrInvalid
	}
	var rawRows []json.RawMessage
	if err := json.Unmarshal(data, &rawRows); err != nil {
		return nil, ErrInvalid
	}
	rows := make([]Row, 0, len(rawRows))
	for _, raw := range rawRows {
		row := Row{}
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(raw, &fields); err != nil || fields == nil {
			row.InvalidReason = "malformed_row"
			rows = append(rows, row)
			continue
		}
		var extra []string
		for k := range fields {
			if !allowedFields[k] {
				extra = append(extra, k)
			}
		}
		if len(extra) > 0 {
			sort.Strings(extra)
			row.InvalidReason = "extra_field:" + strings.Join(extra, ",")
			// Preserve safe identifiers for the report, never field values.
			_ = json.Unmarshal(fields["source"], &row.Source)
			_ = json.Unmarshal(fields["legacy_user_id"], &row.LegacyID)
			rows = append(rows, row)
			continue
		}
		decode := func(name string, dst any) bool {
			v, ok := fields[name]
			if !ok {
				return true
			}
			return json.Unmarshal(v, dst) == nil
		}
		if !decode("source", &row.Source) || !decode("legacy_user_id", &row.LegacyID) || !decode("name", &row.Name) ||
			!decode("login", &row.Login) || !decode("telegram_user_id", &row.TelegramUserID) {
			row.InvalidReason = "wrong_type"
			rows = append(rows, row)
			continue
		}
		if err := validateRow(&row); err != "" {
			row.InvalidReason = err
		}
		rows = append(rows, row)
	}
	return rows, nil
}

func validText(s string, max int) bool {
	return s != "" && len(s) <= max && strings.TrimSpace(s) == s && !strings.ContainsAny(s, "\x00\r\n\t")
}

func validateRow(r *Row) string {
	if !validText(r.Source, 64) {
		return "invalid_source"
	}
	if !validText(r.LegacyID, 128) {
		return "invalid_legacy_user_id"
	}
	if !validText(r.Name, 256) {
		return "invalid_name"
	}
	if r.Login != "" && !loginPattern.MatchString(r.Login) {
		return "invalid_login"
	}
	if r.TelegramUserID < 0 {
		return "invalid_telegram_user_id"
	}
	return ""
}

func rowKey(r Row) string { return r.Source + "\x00" + r.LegacyID }

func (s *Service) DryRun(ctx context.Context, epoch int64, data []byte) (Report, error) {
	if s.Catalog == nil || s.Accounts == nil || epoch < 1 {
		return Report{}, ErrInvalid
	}
	rows, err := ParseExport(data)
	if err != nil {
		return Report{}, err
	}
	report := Report{Epoch: epoch, Counts: map[RowStatus]int{}}
	seen := map[string]Row{}
	batchLogins := map[string]string{}
	batchTelegram := map[int64]string{}
	for _, row := range rows {
		rr := ReportRow{Source: row.Source, LegacyID: row.LegacyID, Name: row.Name}
		if row.InvalidReason != "" {
			rr.Status = StatusInvalid
			rr.Reason = row.InvalidReason
			report.add(rr)
			continue
		}
		key := rowKey(row)
		if prev, ok := seen[key]; ok {
			rr.Status = StatusDuplicate
			if prev != row {
				rr.Status = StatusConflict
				rr.Reason = "duplicate_legacy_id"
			}
			report.add(rr)
			continue
		}
		seen[key] = row
		lookup, exists, err := s.Catalog.LookupImport(ctx, row.Source, row.LegacyID)
		if err != nil {
			return Report{}, err
		}
		switch {
		case exists && lookup.Tombstoned:
			rr.Status = StatusConflict
			rr.Reason = "deleted_catalog_user"
			rr.CatalogUserID = lookup.User.ID
		case exists && lookup.ImportedName != row.Name:
			rr.Status = StatusConflict
			rr.Reason = "name_mismatch"
			rr.CatalogUserID = lookup.User.ID
		case exists:
			rr.Status = StatusExisting
			rr.CatalogUserID = lookup.User.ID
		default:
			rr.Status = StatusNew
		}
		if rr.Status == StatusNew || rr.Status == StatusExisting {
			if row.Login != "" {
				if prevKey, taken := batchLogins[row.Login]; taken && prevKey != key {
					rr.Status = StatusConflict
					rr.Reason = "login_duplicate_in_batch"
				}
			}
			if row.TelegramUserID > 0 {
				if prevKey, taken := batchTelegram[row.TelegramUserID]; taken && prevKey != key {
					rr.Status = StatusConflict
					rr.Reason = "telegram_duplicate_in_batch"
				}
			}
			if rr.Status != StatusConflict {
				if reason, conflict := s.accountConflict(ctx, row, lookup.User.ID, exists); conflict {
					rr.Status = StatusConflict
					rr.Reason = reason
				}
			}
			if rr.Status == StatusNew || rr.Status == StatusExisting {
				if row.Login != "" {
					batchLogins[row.Login] = key
				}
				if row.TelegramUserID > 0 {
					batchTelegram[row.TelegramUserID] = key
				}
			}
		}
		if s.Store != nil && (rr.Status == StatusNew || rr.Status == StatusExisting) {
			if b, ok, err := s.Store.GetBinding(ctx, row.Source, row.LegacyID); err != nil {
				return Report{}, err
			} else if ok {
				rr.ProfileID = b.ProfileID
				rr.AccountBound = b.ActorID != ""
			}
		}
		report.add(rr)
	}
	return report, nil
}

func (r *Report) add(row ReportRow) {
	r.Counts[row.Status]++
	r.Rows = append(r.Rows, row)
}

func (s *Service) accountConflict(ctx context.Context, row Row, catalogUserID string, exists bool) (string, bool) {
	if row.Login != "" {
		acc, err := s.Accounts.FindByLogin(ctx, row.Login)
		if err == nil {
			if !exists || acc.ActorID != catalogUserID {
				return "login_taken", true
			}
		} else if !errors.Is(err, accounts.ErrNotFound) {
			return "account_lookup_failed", true
		}
	}
	if row.TelegramUserID > 0 {
		acc, err := s.Accounts.FindByTelegramID(ctx, row.TelegramUserID)
		if err == nil {
			if !exists || acc.ActorID != catalogUserID {
				return "telegram_taken", true
			}
		} else if !errors.Is(err, accounts.ErrNotFound) {
			return "account_lookup_failed", true
		}
	}
	return "", false
}

func operationID(source, legacy string) string {
	sum := sha256.Sum256([]byte(source + "\x00" + legacy))
	return "imp-" + hex.EncodeToString(sum[:16])
}

func (s *Service) Apply(ctx context.Context, epoch int64, data []byte, opts ApplyOptions) (Report, error) {
	if s.Store == nil {
		return Report{}, ErrInvalid
	}
	report, err := s.DryRun(ctx, epoch, data)
	if err != nil {
		return report, err
	}
	if !opts.SkipInvalid && report.Counts[StatusInvalid] > 0 {
		return report, ErrInvalid
	}
	if !opts.KeepExistingOnConflict && report.Counts[StatusConflict] > 0 {
		return report, ErrConflict
	}
	parsed, _ := ParseExport(data)
	byKey := map[string]Row{}
	for _, row := range parsed {
		if row.InvalidReason == "" {
			if _, exists := byKey[rowKey(row)]; !exists {
				byKey[rowKey(row)] = row
			}
		}
	}
	for i := range report.Rows {
		rr := &report.Rows[i]
		if rr.Status == StatusInvalid || rr.Status == StatusConflict || rr.Status == StatusDuplicate {
			continue
		}
		row, found := byKey[rr.Source+"\x00"+rr.LegacyID]
		if !found {
			continue
		}
		user, err := s.Catalog.Import(ctx, epoch, catalog.Import{Source: row.Source, LegacyID: row.LegacyID, Name: row.Name})
		if errors.Is(err, catalog.ErrConflict) {
			rr.Status = StatusConflict
			rr.Reason = "catalog_conflict"
			if !opts.KeepExistingOnConflict {
				return report, ErrConflict
			}
			continue
		}
		if err != nil {
			return report, err
		}
		rr.CatalogUserID = user.ID
		if err := s.bindAccount(ctx, row, user.ID); err != nil {
			rr.Status = StatusConflict
			rr.Reason = err.Error()
			if !opts.KeepExistingOnConflict {
				return report, ErrConflict
			}
			continue
		}
		rr.AccountBound = row.Login != ""
		binding, ok, err := s.Store.GetBinding(ctx, row.Source, row.LegacyID)
		if err != nil {
			return report, err
		}
		if !ok {
			binding = Binding{Source: row.Source, LegacyID: row.LegacyID, ActorID: user.ID, CatalogUserID: user.ID, UpdatedAt: s.now()}
		}
		if binding.ActorID != user.ID || binding.CatalogUserID != user.ID {
			rr.Status = StatusConflict
			rr.Reason = "binding_conflict"
			if !opts.KeepExistingOnConflict {
				return report, ErrConflict
			}
			continue
		}
		if binding.ProfileID == "" && opts.IssueProfile && s.Issuer != nil && s.Protocol != "" {
			res, err := s.Issuer.IssueProfile(ctx, user.ID, newProfileID(), operationID(row.Source, row.LegacyID), s.Protocol)
			if err != nil {
				return report, err
			}
			binding.ProfileID = res.ProfileID
		}
		if err := s.Store.SaveBinding(ctx, binding); err != nil {
			return report, err
		}
		rr.ProfileID = binding.ProfileID
	}
	report.Applied = true
	if s.Store != nil {
		if err := s.Store.SaveBatch(ctx, report); err != nil {
			return report, err
		}
	}
	_ = s.Accounts.RecordAudit(ctx, accounts.AuditEvent{Action: "user_import", Outcome: "Applied", Detail: fmt.Sprintf("new=%d existing=%d conflict=%d invalid=%d", report.Counts[StatusNew], report.Counts[StatusExisting], report.Counts[StatusConflict], report.Counts[StatusInvalid])})
	return report, nil
}

func newProfileID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return ""
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

func (s *Service) bindAccount(ctx context.Context, row Row, catalogUserID string) error {
	if row.Login == "" {
		if row.TelegramUserID > 0 {
			return errors.New("login_required_for_binding")
		}
		return nil
	}
	acc, err := s.Accounts.FindByLogin(ctx, row.Login)
	if errors.Is(err, accounts.ErrNotFound) {
		return s.Accounts.Create(ctx, accounts.Account{ActorID: catalogUserID, Login: row.Login, Role: "user", TelegramUserID: row.TelegramUserID})
	}
	if err != nil {
		return errors.New("account_lookup_failed")
	}
	if acc.ActorID != catalogUserID {
		return errors.New("login_taken")
	}
	if row.TelegramUserID > 0 && acc.TelegramUserID != row.TelegramUserID {
		if acc.TelegramUserID != 0 {
			return errors.New("telegram_taken")
		}
		if err := s.Accounts.BindTelegram(ctx, acc.ActorID, row.TelegramUserID); err != nil {
			return errors.New("telegram_taken")
		}
	}
	return nil
}
