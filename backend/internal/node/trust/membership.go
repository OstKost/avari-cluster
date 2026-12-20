package trust

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/x509"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"time"
)

var (
	ErrMissingNodeEvent  = errors.New("node event predecessor missing")
	ErrNodeEventConflict = errors.New("node event conflicts with recorded history")
)

// ApplyMembership verifies an authority-signed node enrollment, rotation or revocation.
// TLS and result-signing keys are distinct and bound to one node identity.
func (r *SignedRegistry) ApplyMembership(ctx context.Context, token string) error {
	if len(token) == 0 || len(token) > 65536 {
		return ErrUnauthorized
	}
	payload, err := verifyJWS(token, "avari-node-event-v1", r.root)
	if err != nil {
		return ErrUnauthorized
	}
	fields, ok := array(payload, 7)
	if !ok {
		return ErrUnauthorized
	}
	var typ, cluster, nodeID, action string
	var version uint64
	var spki, signing []byte
	if !decode(fields[0], &typ) || !decode(fields[1], &cluster) || !decode(fields[2], &nodeID) || !decode(fields[3], &version) || !decode(fields[4], &action) || !decode(fields[5], &spki) || !decode(fields[6], &signing) {
		return ErrUnauthorized
	}
	if typ != "avari-node-event-v1" || cluster != r.cluster || nodeID == "" || len(nodeID) > 128 || len(spki) == 0 || len(spki) > 2048 || len(signing) != ed25519.PublicKeySize || !((action == "enroll" && version == 1) || ((action == "revoke" || action == "rotate") && version >= 2 && version <= math.MaxInt64)) {
		return ErrUnauthorized
	}
	public, err := x509.ParsePKIXPublicKey(spki)
	if err != nil {
		return ErrUnauthorized
	}
	canonical, err := x509.MarshalPKIXPublicKey(public)
	if err != nil || !bytes.Equal(canonical, spki) {
		return ErrUnauthorized
	}
	if key, ok := public.(ed25519.PublicKey); ok && bytes.Equal(key, signing) {
		return ErrUnauthorized
	}
	conn, err := r.db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		return err
	}
	defer conn.ExecContext(context.Background(), "ROLLBACK")
	var saved string
	err = conn.QueryRowContext(ctx, "SELECT event_jws FROM node_events WHERE node_id = ? AND version = ?", nodeID, version).Scan(&saved)
	if err == nil {
		if saved != token {
			return ErrNodeEventConflict
		}
		return nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	var last uint64
	if err := conn.QueryRowContext(ctx, "SELECT COALESCE(MAX(version),0) FROM node_events WHERE node_id=?", nodeID).Scan(&last); err != nil {
		return err
	}
	if version != last+1 {
		return ErrMissingNodeEvent
	}
	if action != "revoke" {
		if r.issuer {
			result, err := x509.MarshalPKIXPublicKey(ed25519.PublicKey(signing))
			if err != nil {
				return err
			}
			var used bool
			if err := conn.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM issuer_subjects WHERE spki IN (?,?))", spki, result).Scan(&used); err != nil {
				return err
			}
			if used {
				return ErrNodeEventConflict
			}
		}
		if err := reserveNodeKeys(ctx, conn, spki, signing); err != nil {
			return err
		}
	}
	if version == 1 {
		_, err = conn.ExecContext(ctx, "INSERT INTO nodes (node_id, tls_spki, signing_key, revoked) VALUES (?, ?, ?, 0)", nodeID, spki, signing)
		if err != nil {
			return fmt.Errorf("record node identity: %w", err)
		}
	} else {
		var existingSPKI, existingSigning []byte
		var revoked bool
		err = conn.QueryRowContext(ctx, "SELECT tls_spki, signing_key, revoked FROM nodes WHERE node_id = ?", nodeID).Scan(&existingSPKI, &existingSigning, &revoked)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrMissingNodeEvent
		}
		if err != nil {
			return err
		}
		if revoked {
			return ErrNodeEventConflict
		}
		if action == "rotate" {
			if _, err := conn.ExecContext(ctx, "UPDATE nodes SET tls_spki=?, signing_key=? WHERE node_id=?", spki, signing, nodeID); err != nil {
				return err
			}
		} else {
			if !bytes.Equal(existingSPKI, spki) || !bytes.Equal(existingSigning, signing) {
				return ErrNodeEventConflict
			}
			if _, err := conn.ExecContext(ctx, "UPDATE nodes SET revoked = 1 WHERE node_id = ?", nodeID); err != nil {
				return err
			}
		}
	}
	if _, err := conn.ExecContext(ctx, "INSERT INTO node_events (node_id, version, event_jws) VALUES (?, ?, ?)", nodeID, version, token); err != nil {
		return err
	}
	if _, err := conn.ExecContext(ctx, "INSERT INTO trust_events (event_jws) VALUES (?)", token); err != nil {
		return err
	}
	if _, err := conn.ExecContext(ctx, "COMMIT"); err != nil {
		return err
	}
	return nil
}

// PeerID resolves a TLS-verified certificate against current local membership.
// Certificate chain validation must be done by the TLS transport before this call.
func (r *SignedRegistry) PeerID(ctx context.Context, cert *x509.Certificate) (string, error) {
	if cert == nil || len(cert.RawSubjectPublicKeyInfo) == 0 || time.Now().Before(cert.NotBefore) || !time.Now().Before(cert.NotAfter) {
		return "", ErrUnauthorized
	}
	var node string
	var revoked bool
	err := r.db.QueryRowContext(ctx, "SELECT node_id, revoked FROM nodes WHERE tls_spki = ?", cert.RawSubjectPublicKeyInfo).Scan(&node, &revoked)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrUnauthorized
	}
	if err != nil {
		return "", err
	}
	if revoked {
		return "", ErrUnauthorized
	}
	return node, nil
}

// ResolveOwner returns the current member's independently registered signing key.
func (r *SignedRegistry) ResolveOwner(ctx context.Context, nodeID string) (ed25519.PublicKey, error) {
	var key []byte
	var revoked bool
	err := r.db.QueryRowContext(ctx, "SELECT signing_key, revoked FROM nodes WHERE node_id = ?", nodeID).Scan(&key, &revoked)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrUnauthorized
	}
	if err != nil {
		return nil, err
	}
	if revoked || len(key) != ed25519.PublicKeySize {
		return nil, ErrUnauthorized
	}
	return ed25519.PublicKey(key), nil
}

// Reserve canonical SPKIs across both roles and all generations. A rollback of
// the membership transaction also rolls back the reservations.
func reserveNodeKeys(ctx context.Context, conn *sql.Conn, spki, signing []byte) error {
	result, err := x509.MarshalPKIXPublicKey(ed25519.PublicKey(signing))
	if err != nil {
		return err
	}
	res, err := conn.ExecContext(ctx, "INSERT OR IGNORE INTO used_node_keys(spki) VALUES (?),(?)", spki, result)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n != 2 {
		return ErrNodeEventConflict
	}
	return nil
}

func migrateNodeKeys(ctx context.Context, conn *sql.Conn, root ed25519.PublicKey) error {
	if _, err := conn.ExecContext(ctx, "CREATE TABLE used_node_keys(spki BLOB PRIMARY KEY NOT NULL)"); err != nil {
		return err
	}
	rootDER, err := x509.MarshalPKIXPublicKey(root)
	if err != nil {
		return err
	}
	if _, err := conn.ExecContext(ctx, "INSERT INTO used_node_keys VALUES (?)", rootDER); err != nil {
		return err
	}
	// Before v4 a node could only be enrolled and revoked, so nodes contains
	// every historical pair, including those belonging to revoked members.
	rows, err := conn.QueryContext(ctx, "SELECT tls_spki,signing_key FROM nodes")
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var tlsKey, result []byte
		if err := rows.Scan(&tlsKey, &result); err != nil {
			return err
		}
		if err := reserveNodeKeys(ctx, conn, tlsKey, result); err != nil {
			return err
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	_, err = conn.ExecContext(ctx, "PRAGMA user_version=4")
	return err
}

// CurrentNodeKeys returns the public keys needed to issue a matching revocation.
func (r *SignedRegistry) CurrentNodeKeys(ctx context.Context, id string) ([]byte, ed25519.PublicKey, error) {
	var spki, signing []byte
	err := r.db.QueryRowContext(ctx, "SELECT tls_spki,signing_key FROM nodes WHERE node_id=? AND revoked=0", id).Scan(&spki, &signing)
	return spki, signing, err
}

// MembershipHistory exports only node events, in predecessor order.
func (r *SignedRegistry) MembershipHistory(ctx context.Context) ([]string, error) {
	return r.historyTokens(ctx, "SELECT event_jws FROM node_events ORDER BY rowid")
}

// TrustHistory includes grant predecessors as well as revocations.
func (r *SignedRegistry) TrustHistory(ctx context.Context) ([]string, error) {
	return r.historyTokens(ctx, "SELECT event_jws FROM trust_events ORDER BY sequence")
}

func (r *SignedRegistry) historyTokens(ctx context.Context, query string) ([]string, error) {
	rows, err := r.db.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var events []string
	for rows.Next() {
		var token string
		if err := rows.Scan(&token); err != nil {
			return nil, err
		}
		events = append(events, token)
	}
	return events, rows.Err()
}
