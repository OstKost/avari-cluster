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
		{"admin", "create", true}, {"tma-user", "create", false}, {"mobile-user", "create", false}, {"administrator", "create", false}, {"legacy", "create", false},
		{"admin", "revoke", true}, {"superadmin", "create", false},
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
		{"admin", "block", true},
		{"admin", "unblock", true},
		{"admin", "create", true},
		{"admin", "critical:create", true},
		{"admin", "revoke", true},
		{"admin", "critical:export", true},
		{"admin", "export", true},
		{"admin", "critical:rotate", true},
		{"admin", "rotate", true},
		{"admin", "critical:revoke", true},
		{"admin", "self:profile:read", false},
		{"admin", "self:profile:create", false},
		{"tma-user", "block", false},
		{"tma-user", "unblock", false},
		{"tma-user", "create", false},
		{"tma-user", "critical:create", false},
		{"tma-user", "revoke", false},
		{"mobile-user", "create", false},
		{"mobile-user", "critical:create", false},
		{"", "create", false},
		{"", "critical:create", false},
		{"", "revoke", false},
		{"unknown-role", "create", false},
		{"unknown-role", "critical:create", false},
		{"unknown-role", "revoke", false},
		{"superadmin", "create", false},
		{"superadmin", "critical:create", false},
		{"admin:v1", "create", false},
		{"admin,user", "create", false},
		{"admin", "", false},
		{"tma-user", "", false},
		{"admin", "read", false},
		{"admin", "delete", false},
		{"admin", "critical:delete", false},
		{"admin", "CREATE", false},
		{"admin", "create ", false},
		{"unknown-role", "delete", false},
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
	fields := []any{current, "lab", "grant", subject, "owner", "profile", "critical:create", 1, 100, "admin"}
	token := sign(t, root, current, fields)
	if _, err := parseGrant(token, pub[:31], false); !errors.Is(err, ErrUnauthorized) {
		t.Fatal("invalid authority key accepted")
	}
	g, err := parseGrant(token, pub, false)
	if err != nil || g.role != "admin" || g.action != "critical:create" || !g.subject.Equal(subject) || g.owner != "owner" || g.id != "grant" || g.profile != "profile" || g.cluster != "lab" || g.start != 1 || g.end != 100 {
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
	for index, value := range []any{legacy, "", "", subject[:31], "", "", "unknown", 0, 1, "unknown-role"} {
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
