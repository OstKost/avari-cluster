package main

import (
	"context"
	"crypto/ed25519"
	"crypto/x509"
	"encoding/json"
	"errors"
	"io"
	"time"

	"github.com/OstKost/avari-cluster/backend/internal/node/trust"
)

type grantOptions struct {
	id, role, profile, scope, subject, user, actor string
	epoch                                          int64
}
type grantOutput struct {
	Grant   string `json:"grant"`
	Event   string `json:"event"`
	Revoked bool   `json:"revoked"`
}

func (g grantOptions) run(ctx context.Context, reg *trust.SignedRegistry, key ed25519.PrivateKey, action, cluster, owner string, ttl time.Duration, now time.Time, out io.Writer) error {
	if g.id == "" {
		return errors.New("missing grant ID")
	}
	const grantType = "avari-grant-v2"
	const eventType = "avari-grant-event-v1"
	var record grantOutput
	var err error
	catalog := action == "issue-catalog-grant"
	if !catalog && (g.epoch != 0 || g.user != "") {
		return errors.New("catalog options require issue-catalog-grant")
	}
	if action == "issue-grant" || catalog {
		if catalog && !trust.ValidCatalogScope(g.role, g.scope, g.user) {
			return trust.ErrUnauthorized
		}
		if catalog && (g.profile != "" || g.epoch < 1) {
			return errors.New("expected catalog epoch without profile")
		}
		if (!catalog && g.profile == "") || g.role == "" || g.scope == "" || ttl < time.Second || ttl%time.Second != 0 {
			return errors.New("expected resource, role, scope and positive whole-second TTL")
		}
		if _, err := reg.ResolveOwner(ctx, owner); err != nil {
			return err
		}
		der, err := read(g.subject, "PUBLIC KEY")
		if err != nil {
			return err
		}
		pub, err := x509.ParsePKIXPublicKey(der)
		if err != nil {
			return err
		}
		subject, ok := pub.(ed25519.PublicKey)
		if !ok || subject.Equal(key.Public()) {
			return errors.New("expected independent Ed25519 subject key")
		}

		if catalog {
			const typ = trust.CatalogGrantType
			record.Grant, err = sign(key, typ, []any{typ, cluster, g.id, subject, owner, g.epoch, g.user, g.scope, now.Unix(), now.Add(ttl).Unix(), g.role})
		} else {
			record.Grant, err = sign(key, grantType, []any{grantType, cluster, g.id, subject, owner, g.profile, g.scope, now.Unix(), now.Add(ttl).Unix(), g.role})
		}
		if err != nil {
			return err
		}
		record.Event, err = sign(key, eventType, []any{eventType, cluster, g.id, 1, "issue", record.Grant})
		if err != nil {
			return err
		}
	} else {
		record.Grant, record.Event, record.Revoked, err = reg.GrantRecord(ctx, g.id)
		if err != nil {
			return err
		}
		if action == "revoke-grant" && !record.Revoked {
			record.Event, err = sign(key, eventType, []any{eventType, cluster, g.id, 2, "revoke", record.Grant})
			if err != nil {
				return err
			}
			record.Revoked = true
		}
	}
	if action != "show-grant" {
		if err := reg.ApplyGrantEvent(ctx, record.Event); err != nil {
			return err
		}
	}
	if action == "issue-grant" || catalog {
		record.Grant, record.Event, record.Revoked, err = reg.GrantRecord(ctx, g.id)
		if err != nil {
			return err
		}
		if record.Revoked {
			return errors.New("grant already revoked")
		}
	}
	return json.NewEncoder(out).Encode(record)
}

func (g grantOptions) runSession(ctx context.Context, reg *trust.SignedRegistry, key ed25519.PrivateKey, cluster, owner string, ttl time.Duration, now time.Time, out io.Writer) error {
	if g.id == "" || g.actor == "" || g.role == "" || g.scope == "" || ttl < time.Second || ttl%time.Second != 0 {
		return errors.New("expected grant, actor, role, scope and positive whole-second TTL")
	}
	if owner == "" {
		owner = "*"
	}
	if g.profile == "" {
		g.profile = "*"
	}
	grant, err := trust.SignGrantV3(key, trust.GrantV3{Typ: trust.GrantV3Type, Cluster: cluster, GrantID: g.id, ActorID: g.actor, OwnerID: owner, ProfileID: g.profile, Action: g.scope, Role: g.role, NotBefore: now.Unix(), NotAfter: now.Add(ttl).Unix()})
	if err != nil {
		return err
	}
	const eventType = "avari-grant-event-v1"
	event, err := sign(key, eventType, []any{eventType, cluster, g.id, 1, "issue", grant})
	if err != nil {
		return err
	}
	if err := reg.ApplyGrantEvent(ctx, event); err != nil {
		return err
	}
	record := grantOutput{Grant: grant, Event: event}
	return json.NewEncoder(out).Encode(record)
}
