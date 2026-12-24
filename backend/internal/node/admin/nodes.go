package admin

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
	"unicode/utf8"
)

type NodeInput struct {
	ID             string   `json:"id"`
	Role           string   `json:"role"`
	Address        string   `json:"address"`
	Access         string   `json:"access"`
	Protocols      []string `json:"protocols"`
	Name           string   `json:"name,omitempty"`
	Country        string   `json:"country,omitempty"`
	AuthorityEvent string   `json:"authority_event"`
}

type NodeMeta struct {
	ID        string   `json:"id"`
	Role      string   `json:"role"`
	Address   string   `json:"address"`
	Access    string   `json:"access"`
	Protocols []string `json:"protocols"`
	Name      string   `json:"name,omitempty"`
	Country   string   `json:"country,omitempty"`
	Version   uint64   `json:"version"`
	UpdatedAt string   `json:"updated_at,omitempty"`
}

const (
	maxNodeNameRunes    = 128
	maxNodeCountryRunes = 64
)

func validOptionalNodeText(value string, max int) bool {
	if value == "" {
		return true
	}
	if !utf8.ValidString(value) || utf8.RuneCountInString(value) > max {
		return false
	}
	for _, r := range value {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}

func DecodeNodePayload(raw []byte) (NodeInput, error) {
	var in NodeInput
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if dec.Decode(&in) != nil || dec.Decode(new(any)) == nil {
		return in, ErrInvalid
	}
	if stringsTrim(in.AuthorityEvent) != in.AuthorityEvent {
		return in, ErrInvalid
	}
	return in, nil
}

func (s *Store) ValidateNodeInput(in NodeInput, op Operation) error {
	if !ValidID(in.ID) || op.TargetID != in.ID || !ValidNodeRole(in.Role) || !ValidNodeAccess(in.Access) ||
		!ValidNodeAddress(in.Address) || !ValidProtocols(in.Protocols) ||
		!validOptionalNodeText(in.Name, maxNodeNameRunes) || !validOptionalNodeText(in.Country, maxNodeCountryRunes) {
		return ErrInvalid
	}
	return nil
}

func nodeVersionTx(ctx context.Context, tx *sql.Tx, id string) (uint64, bool, error) {
	var version uint64
	err := tx.QueryRowContext(ctx, "SELECT version FROM nodes WHERE node_id=?", id).Scan(&version)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, nil
	}
	return version, err == nil, err
}

func protocolsEqual(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func (s *Store) eventMatchesNode(ev NodeEvent, op Operation, in NodeInput, version uint64) error {
	if ev.Cluster != s.cluster || ev.OperationID != op.OperationID || ev.ActorID != op.ActorID ||
		ev.NodeID != in.ID || ev.Version != version || ev.Role != in.Role || ev.Address != in.Address ||
		ev.Access != in.Access || ev.Name != in.Name || ev.Country != in.Country ||
		!protocolsEqual(ev.Protocols, normalizeProtocols(in.Protocols)) {
		return ErrConflict
	}
	return nil
}

func (s *Store) HandleNodeWrite(ctx context.Context, op Operation, in NodeInput) error {
	if op.Status == StatusApplied {
		return nil
	}
	if err := s.ValidateNodeInput(in, op); err != nil {
		return err
	}
	event := NodeEvent{}
	if in.AuthorityEvent != "" {
		verified, err := s.VerifyNodeEvent(in.AuthorityEvent, s.now())
		if err != nil {
			return err
		}
		event = verified
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	current, exists, err := nodeVersionTx(ctx, tx, in.ID)
	if err != nil {
		return err
	}
	nextVersion := current + 1
	if exists {
		if op.ExpectedVersion != current {
			return ErrConflict
		}
	} else {
		if op.ExpectedVersion != 0 {
			return ErrConflict
		}
		nextVersion = 1
	}
	if in.AuthorityEvent == "" {
		handoff := map[string]any{
			"type": "node", "authority_required": true,
			"signing_payload": NodeEvent{
				Typ: NodeEventType, Cluster: s.cluster, OperationID: op.OperationID, ActorID: op.ActorID,
				NodeID: in.ID, Version: nextVersion, Role: in.Role, Address: in.Address, Access: in.Access,
				Protocols: normalizeProtocols(in.Protocols), Name: in.Name, Country: in.Country,
				IssuedAt: s.now().Unix(), Expires: s.now().Add(10 * time.Minute).Unix(),
			},
		}
		raw, _ := json.Marshal(map[string]any{"pending_authority": handoff})
		if _, err := tx.ExecContext(ctx, "UPDATE admin_operations SET result_json=?,updated_at=? WHERE operation_id=? AND status=?", string(raw), s.timestamp(), op.OperationID, StatusAccepted); err != nil {
			return err
		}
		if err := recordAuditTx(ctx, tx, s.now(), op.OperationID, op.ActorID, op.Action, in.ID, "PendingAuthority", "authority signature required"); err != nil {
			return err
		}
		return tx.Commit()
	}
	if err := s.eventMatchesNode(event, op, in, nextVersion); err != nil {
		return err
	}
	protocolsJSON, _ := json.Marshal(normalizeProtocols(in.Protocols))
	now := s.now()
	_, err = tx.ExecContext(ctx, `INSERT INTO nodes(node_id,role,address,access,protocols_json,name,country,version,event_jws,updated_at)
		VALUES(?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(node_id) DO UPDATE SET role=excluded.role,address=excluded.address,access=excluded.access,protocols_json=excluded.protocols_json,name=excluded.name,country=excluded.country,version=excluded.version,event_jws=excluded.event_jws,updated_at=excluded.updated_at`,
		in.ID, in.Role, in.Address, in.Access, string(protocolsJSON), in.Name, in.Country, nextVersion, in.AuthorityEvent, now.UTC().Format(time.RFC3339Nano))
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO node_history(node_id,version,action,event_jws,actor_id,at) VALUES(?,?,?,?,?,?)",
		in.ID, nextVersion, "upsert", in.AuthorityEvent, op.ActorID, now.UTC().Format(time.RFC3339Nano)); err != nil {
		return err
	}
	if err := completeTx(ctx, tx, now, op, in.ID, "node metadata applied", map[string]any{"id": in.ID, "version": nextVersion}); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) ApplyNodeAuthorityEvent(ctx context.Context, token string) error {
	ev, err := s.VerifyNodeEvent(token, s.now())
	if err != nil {
		return err
	}
	op, err := s.Operation(ctx, ev.OperationID)
	if err != nil {
		return err
	}
	if op.Action != "node:write" {
		return ErrConflict
	}
	in, err := DecodeNodePayload(op.Payload)
	if err != nil {
		return err
	}
	in.AuthorityEvent = token
	return s.HandleNodeWrite(ctx, op, in)
}

func (s *Store) ListNodeMetadata(ctx context.Context) ([]NodeMeta, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT node_id,role,address,access,protocols_json,name,country,version,updated_at FROM nodes ORDER BY node_id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []NodeMeta
	for rows.Next() {
		var m NodeMeta
		var protocols string
		if err := rows.Scan(&m.ID, &m.Role, &m.Address, &m.Access, &protocols, &m.Name, &m.Country, &m.Version, &m.UpdatedAt); err != nil {
			return nil, err
		}
		if json.Unmarshal([]byte(protocols), &m.Protocols) != nil {
			m.Protocols = []string{}
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// ListCascadeEndpointIDs returns node identifiers referenced by stored
// cascades without querying the runtime gate. Availability projections use it
// to derive double-hop capability cheaply.
func (s *Store) ListCascadeEndpointIDs(ctx context.Context) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT entry_id,exit_id,exits_json FROM cascades WHERE status != 'Unavailable'`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var entryID, exitID, exitsRaw string
		if err := rows.Scan(&entryID, &exitID, &exitsRaw); err != nil {
			return nil, err
		}
		if entryID != "" {
			out = append(out, entryID)
		}
		if exitID != "" {
			out = append(out, exitID)
		}
		var exits []struct {
			ID      string `json:"id"`
			Enabled bool   `json:"enabled"`
		}
		if json.Unmarshal([]byte(exitsRaw), &exits) == nil {
			for _, ex := range exits {
				if ex.Enabled && ex.ID != "" {
					out = append(out, ex.ID)
				}
			}
		}
	}
	return out, rows.Err()
}
