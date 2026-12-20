package trust

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/OstKost/avari-cluster/backend/internal/node/commands"
	"github.com/OstKost/avari-cluster/backend/internal/node/profiles"
	"github.com/OstKost/avari-cluster/backend/internal/node/storage"
)

func TestSignedRolesOnAdmissionAndOwner(t *testing.T) {
	ctx := context.Background()
	check := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	pub, root, e := ed25519.GenerateKey(rand.Reader)
	check(e)
	subject, actor, e := ed25519.GenerateKey(rand.Reader)
	check(e)
	for _, tc := range []struct {
		role, action string
		allowed      bool
	}{
		{"desktop-admin", "create", true}, {"web-admin", "create", true}, {"web-admin", "critical:create", false}, {"tma-user", "create", false}, {"mobile-user", "create", false}, {"administrator", "create", false}, {"legacy", "create", false},
		{"web-admin", "revoke", true}, {"desktop-admin", "revoke", true},
	} {
		t.Run(tc.role+"-"+tc.action, func(t *testing.T) {
			check := func(e error) {
				t.Helper()
				if e != nil {
					t.Fatal(e)
				}
			}
			dir := t.TempDir()
			reg, e := OpenRegistry(filepath.Join(dir, "trust.db"), "lab", pub)
			check(e)
			defer reg.Close()
			db, e := storage.Open(filepath.Join(dir, "ops.db"))
			check(e)
			defer db.Close()
			now := time.Unix(100, 0)
			v, e := New("lab", pub, reg, func() time.Time { return now })
			check(e)
			svc, e := commands.New("b", db, v)
			check(e)
			cmd := profiles.Command{OperationID: "op", ProfileID: "p", OwnerID: "b", Kind: profiles.Create, Protocol: "awg"}
			fields := []any{"avari-grant-v2", "lab", "g", subject, "b", "p", tc.action, 1, 200, tc.role}
			if tc.role == "legacy" {
				fields[0] = "avari-grant-v1"
				fields = fields[:9]
			}
			grant := sign(t, root, fields[0].(string), fields)
			issue := sign(t, root, "avari-grant-event-v1", []any{"avari-grant-event-v1", "lab", "g", 1, "issue", grant})
			err := reg.ApplySigned(ctx, issue)
			if tc.allowed || tc.role == "legacy" {
				check(err)
			} else if !errors.Is(err, ErrUnauthorized) {
				t.Fatalf("invalid role registered: %v", err)
			}
			if tc.action == "revoke" {
				cmd.Kind = profiles.Revoke
				cmd.Protocol = ""
				cmd.ExpectedVersion = 1
			}
			signed := func(c profiles.Command) []byte {
				signature := sign(t, actor, "avari-command-v1", []any{"avari-command-v1", "lab", "g", c.OperationID, c.ProfileID, c.OwnerID, c.Protocol, c.ExpectedVersion, c.Kind})
				envelope, e := json.Marshal([]string{grant, signature})
				check(e)
				return envelope
			}
			envelope := signed(cmd)
			foreign := cmd
			foreign.ProfileID = "another-profile"
			if _, e := svc.Submit(ctx, foreign, signed(foreign)); !errors.Is(e, commands.ErrAuthorization) {
				t.Fatalf("out-of-scope profile: %v", e)
			}
			if _, e := db.Get(ctx, "op"); !errors.Is(e, storage.ErrNotFound) {
				t.Fatal("out-of-scope command persisted")
			}
			if !tc.allowed {
				for range 2 {
					if _, e := svc.Submit(ctx, cmd, envelope); !errors.Is(e, commands.ErrAuthorization) {
						t.Fatalf("admission %v", e)
					}
				}
				if _, e := db.Get(ctx, "op"); !errors.Is(e, storage.ErrNotFound) {
					t.Fatal("denied command persisted")
				}
				// Simulate an entry node forwarding an unauthorized record.
				_, e = db.AcceptSigned(ctx, cmd, envelope)
				check(e)
				if _, e := svc.Decide(ctx, "op"); e == nil {
					t.Fatal("owner authorized denied command")
				}
				return
			}
			_, e = svc.Submit(ctx, cmd, envelope)
			check(e)
			now = time.Unix(200, 0)
			if _, e := svc.Decide(ctx, "op"); e == nil {
				t.Fatal("expired grant executed")
			}
			if e := svc.AuthorizeExecution(ctx, "op"); e == nil {
				t.Fatal("expired grant reached runtime")
			}
			op, e := db.Get(ctx, "op")
			check(e)
			if op.Status != storage.AcceptedLocally {
				t.Fatalf("unexpected status %v", op.Status)
			}
		})
	}
}

func TestRoleMatrix(t *testing.T) {
	for _, tc := range []struct {
		role, action string
		want         bool
	}{
		{"desktop-admin", "block", true},
		{"desktop-admin", "unblock", true},
		{"web-admin", "block", true},
		{"web-admin", "unblock", true},
		{"tma-user", "block", false},
		{"tma-user", "unblock", false},
		{"mobile-user", "block", false},
		{"mobile-user", "unblock", false},
		{"desktop-admin", "create", true},
		{"desktop-admin", "critical:create", true},
		{"desktop-admin", "revoke", true},
		{"web-admin", "create", true},
		{"web-admin", "critical:create", false},
		{"web-admin", "revoke", true},
		{"tma-user", "create", false},
		{"tma-user", "critical:create", false},
		{"tma-user", "revoke", false},
		{"mobile-user", "create", false},
		{"mobile-user", "critical:create", false},
		{"mobile-user", "revoke", false},
		{"", "create", false},
		{"", "critical:create", false},
		{"", "revoke", false},
		{"unknown-role", "create", false},
		{"unknown-role", "critical:create", false},
		{"unknown-role", "revoke", false},
		{"admin", "create", false},
		{"admin", "critical:create", false},
		{"admin", "revoke", false},
		{"v1-desktop-admin", "create", false},
		{"v1-desktop-admin", "critical:create", false},
		{"v1-desktop-admin", "revoke", false},
		{"desktop-admin:v1", "create", false},
		{"desktop-admin:v1", "critical:create", false},
		{"desktop-admin:v1", "revoke", false},
		{"desktop-admin,web-admin", "create", false},
		{"desktop-admin,web-admin", "critical:create", false},
		{"desktop-admin,web-admin", "revoke", false},
		{"desktop-admin", "", false},
		{"web-admin", "", false},
		{"tma-user", "", false},
		{"mobile-user", "", false},
		{"desktop-admin", "read", false},
		{"web-admin", "read", false},
		{"tma-user", "read", false},
		{"mobile-user", "read", false},
		{"desktop-admin", "delete", false},
		{"web-admin", "delete", false},
		{"tma-user", "delete", false},
		{"mobile-user", "delete", false},
		{"desktop-admin", "critical:delete", false},
		{"web-admin", "critical:delete", false},
		{"tma-user", "critical:delete", false},
		{"mobile-user", "critical:delete", false},
		{"desktop-admin", "critical:export", true},
		{"desktop-admin", "export", false},
		{"web-admin", "critical:export", false},
		{"tma-user", "critical:export", false},
		{"mobile-user", "critical:export", false},
		{"desktop-admin", "critical:rotate", true},
		{"desktop-admin", "rotate", false},
		{"web-admin", "critical:rotate", false},
		{"mobile-user", "critical:rotate", false},
		{"tma-user", "critical:rotate", false},
		{"desktop-admin", "critical:revoke", false},
		{"web-admin", "critical:revoke", false},
		{"tma-user", "critical:revoke", false},
		{"mobile-user", "critical:revoke", false},
		{"desktop-admin", "CREATE", false},
		{"web-admin", "CREATE", false},
		{"tma-user", "CREATE", false},
		{"mobile-user", "CREATE", false},
		{"desktop-admin", "create ", false},
		{"web-admin", "create ", false},
		{"tma-user", "create ", false},
		{"mobile-user", "create ", false},
		{"unknown-role", "delete", false},
		{"v1-desktop-admin", "read", false},
		{"", "", false},
	} {
		if got := permits(tc.role, tc.action); got != tc.want {
			t.Errorf("permits(%q,%q)=%v want %v", tc.role, tc.action, got, tc.want)
		}
	}
}

func TestGrantRoleParsing(t *testing.T) {
	pub, root, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	subject, other, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	const current = "avari-grant-v2"
	const legacy = "avari-grant-v1"
	fields := []any{current, "lab", "grant", subject, "owner", "profile", "critical:create", 1, 100, "desktop-admin"}
	token := sign(t, root, current, fields)
	if _, err := parseGrant(token, pub[:31], false); !errors.Is(err, ErrUnauthorized) {
		t.Fatal("invalid authority key accepted")
	}
	g, err := parseGrant(token, pub, false)
	if err != nil || g.role != "desktop-admin" || g.action != "critical:create" || !g.subject.Equal(subject) || g.owner != "owner" || g.id != "grant" || g.profile != "profile" || g.cluster != "lab" || g.start != 1 || g.end != 100 {
		t.Fatalf("claims not preserved: %v", err)
	}
	reject := func(token string) {
		t.Helper()
		for _, history := range []bool{false, true} {
			if _, err := parseGrant(token, pub, history); !errors.Is(err, ErrUnauthorized) {
				t.Fatalf("accepted invalid grant (history=%t): %v", history, err)
			}
		}
	}
	reject(sign(t, other, current, fields))
	reject(sign(t, root, current, fields[:9]))
	reject(sign(t, root, legacy, fields[:9]))
	for index, value := range []any{legacy, "", "", subject[:31], "", "", "unknown", 0, 1, "web-admin"} {
		bad := append([]any(nil), fields...)
		bad[index] = value
		reject(sign(t, root, current, bad))
	}
	fields[0], fields[6] = legacy, "create"
	historical := sign(t, root, legacy, fields[:9])
	if _, err := parseGrant(historical, pub, false); !errors.Is(err, ErrUnauthorized) {
		t.Fatal("legacy grant usable for authorization")
	}
	g, err = parseGrant(historical, pub, true)
	if err != nil || g.role != "" {
		t.Fatalf("legacy ingest: %v", err)
	}
}
