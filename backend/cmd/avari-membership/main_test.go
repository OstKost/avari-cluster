package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/OstKost/avari-cluster/backend/internal/node/catalog"
	"github.com/OstKost/avari-cluster/backend/internal/node/trust"
)

func TestOfflineMembership(t *testing.T) {
	dir := t.TempDir()
	write := func(name, kind string, der []byte) string {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, pem.EncodeToMemory(&pem.Block{Type: kind, Bytes: der}), 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	key := func() ed25519.PrivateKey {
		_, priv, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		return priv
	}
	root := key()
	der, err := x509.MarshalPKCS8PrivateKey(root)
	if err != nil {
		t.Fatal(err)
	}
	common := []string{"-authority", write("root", "PRIVATE KEY", der), "-db", filepath.Join(dir, "offline.db"), "-cluster", "test"}
	fixed := time.Now()
	invoke := func(action string, flags ...string) []byte {
		t.Helper()
		var out bytes.Buffer
		args := append([]string{action}, common...)
		if err := runAt(append(args, flags...), &out, fixed); err != nil {
			t.Fatal(err)
		}
		return out.Bytes()
	}
	reject := func(action string, flags ...string) {
		t.Helper()
		var out bytes.Buffer
		args := append([]string{action}, common...)
		if err := runAt(append(args, flags...), &out, fixed); err == nil || out.Len() != 0 {
			t.Fatalf("%s should fail without output: %v", action, err)
		}
	}
	missing := filepath.Join(dir, "missing.db")
	for _, action := range []string{"enroll", "rotate", "revoke", "export"} {
		reject(action, "-db", missing, "-node", "a", "-version", "1")
		if _, err := os.Stat(missing); !os.IsNotExist(err) {
			t.Fatalf("%s created DB: %v", action, err)
		}
	}
	empty := filepath.Join(dir, "empty.db")
	if err := os.WriteFile(empty, nil, 0600); err != nil {
		t.Fatal(err)
	}
	reject("export", "-db", empty)
	nodeDB := filepath.Join(dir, "other-node.db")
	node, err := trust.OpenRegistry(nodeDB, "test", root.Public().(ed25519.PublicKey))
	if err != nil {
		t.Fatal(err)
	}
	if err := node.Close(); err != nil {
		t.Fatal(err)
	}
	reject("export", "-db", nodeDB)
	invoke("init")
	reject("init")
	if misplaced, err := trust.OpenRegistry(filepath.Join(dir, "offline.db"), "test", root.Public().(ed25519.PublicKey)); err == nil {
		misplaced.Close()
		t.Fatal("node accepted issuer database")
	}
	reject("export", "-cluster", "other")
	other, err := x509.MarshalPKCS8PrivateKey(key())
	if err != nil {
		t.Fatal(err)
	}
	reject("export", "-authority", write("other", "PRIVATE KEY", other))
	var freshLeaf []byte
	for _, pair := range [][2]string{{"enroll", "1"}, {"rotate", "2"}} {
		tls := key()
		leaf := &x509.Certificate{SerialNumber: big.NewInt(1), NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour)}
		raw, err := x509.CreateCertificate(rand.Reader, leaf, leaf, tls.Public(), tls)
		if err != nil {
			t.Fatal(err)
		}
		freshLeaf, err = x509.CreateCertificate(rand.Reader, leaf, leaf, key().Public(), tls)
		if err != nil {
			t.Fatal(err)
		}
		pub, err := x509.MarshalPKIXPublicKey(key().Public())
		if err != nil {
			t.Fatal(err)
		}
		invoke(pair[0], "-node", "a", "-version", pair[1], "-cert", write("leaf", "CERTIFICATE", raw), "-result", write("result", "PUBLIC KEY", pub))
	}
	reject("assign-catalog", "-node", "unknown", "-version", "1")
	reject("assign-catalog", "-node", "a", "-version", "2")
	first := invoke("assign-catalog", "-node", "a", "-version", "1")
	if !bytes.Equal(first, invoke("assign-catalog", "-node", "a", "-version", "1")) {
		t.Fatal("assignment replay changed")
	}
	subject, err := x509.MarshalPKIXPublicKey(key().Public())
	if err != nil {
		t.Fatal(err)
	}
	flags := []string{"-grant", "g", "-node", "a", "-role", "desktop-admin", "-profile", "p", "-scope", "critical:create", "-subject", write("subject", "PUBLIC KEY", subject), "-ttl", "1h"}
	reject("issue-grant", append(flags, "-role", "web-admin")...)
	reject("issue-grant", append(flags, "-node", "unknown")...)
	reject("issue-grant", append(flags, "-ttl", "0s")...)
	issued := invoke("issue-grant", flags...)
	reject("issue-grant", append(flags, "-profile", "another")...)
	if !bytes.Equal(issued, invoke("show-grant", "-grant", "g")) {
		t.Fatal("cannot recover grant")
	}
	var receipt struct {
		Grant, Event string
		Revoked      bool
	}
	if err := json.Unmarshal(issued, &receipt); err != nil || receipt.Revoked {
		t.Fatal("invalid receipt", err)
	}
	replica, err := trust.OpenRegistry(filepath.Join(dir, "replica.db"), "test", root.Public().(ed25519.PublicKey))
	if err != nil {
		t.Fatal(err)
	}
	defer replica.Close()
	ctx := t.Context()
	var members []string
	if err := json.Unmarshal(invoke("export"), &members); err != nil {
		t.Fatal(err)
	}
	users, err := catalog.Open(ctx, replica, "a")
	if err != nil {
		t.Fatal(err)
	}
	if err := users.ApplyEpoch(ctx, strings.TrimSpace(string(first))); err != nil {
		t.Fatal(err)
	}
	input := catalog.Import{Source: "keys", LegacyID: "1", Name: "Ana"}
	if _, err := users.Import(ctx, 1, input); err != trust.ErrUnauthorized {
		t.Fatal("unregistered writer", err)
	}
	for _, event := range members {
		if err := replica.ApplyMembership(ctx, event); err != nil {
			t.Fatal(err)
		}
	}
	user, err := users.Import(ctx, 1, input)
	if err != nil {
		t.Fatal(err)
	}
	gate, err := trust.NewFreshness(replica, "a", time.Minute, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	proof := func() string {
		return strings.TrimSpace(string(invoke("checkpoint", "-node", "a", "-challenge", gate.Challenge(), "-ttl", "30s")))
	}
	if gate.Accept(ctx, proof()) == nil {
		t.Fatal("accepted missing grant")
	}
	if err := replica.ApplySigned(ctx, receipt.Event); err != nil {
		t.Fatal(err)
	}
	if err := gate.Accept(ctx, proof()); err != nil {
		t.Fatal(err)
	}
	if err := gate.CheckCritical(ctx, "test", "g", receipt.Grant); err != nil {
		t.Fatal(err)
	}
	revoked := invoke("revoke-grant", "-grant", "g")
	if !bytes.Equal(revoked, invoke("revoke-grant", "-grant", "g")) {
		t.Fatal("revocation changed")
	}
	if err := json.Unmarshal(revoked, &receipt); err != nil || !receipt.Revoked {
		t.Fatal("invalid revoke", err)
	}
	if err := replica.ApplySigned(ctx, receipt.Event); err != nil {
		t.Fatal(err)
	}
	if err := gate.CheckCritical(ctx, "test", "g", receipt.Grant); err == nil {
		t.Fatal("revocation ignored")
	}
	reject("issue-grant", flags...)
	cold, err := trust.OpenRegistry(filepath.Join(dir, "cold.db"), "test", root.Public().(ed25519.PublicKey))
	if err != nil {
		t.Fatal(err)
	}
	defer cold.Close()
	var history []string
	if err := json.Unmarshal(invoke("export-trust"), &history); err != nil {
		t.Fatal(err)
	}
	for _, event := range history {
		if err := cold.ApplySigned(ctx, event); err != nil {
			t.Fatal(err)
		}
	}
	gate, err = trust.NewFreshness(cold, "a", time.Minute, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	if err := gate.Accept(ctx, proof()); err != nil {
		t.Fatal(err)
	}
	if err := gate.CheckCritical(ctx, "test", "g", receipt.Grant); err == nil {
		t.Fatal("cold restore revived grant")
	}
	reject("issue-grant", append(flags, "-grant", "other", "-subject", filepath.Join(dir, "result"))...)
	reject("rotate", "-node", "a", "-version", "3", "-cert", write("newleaf", "CERTIFICATE", freshLeaf), "-result", filepath.Join(dir, "subject"))
	invoke("revoke", "-node", "a", "-version", "3")
	var events []string
	if err := json.Unmarshal(invoke("export"), &events); err != nil {
		t.Fatal(err)
	}
	if len(events) != 3 {
		t.Fatalf("events: %d", len(events))
	}
	if err := replica.ApplyMembership(ctx, events[2]); err != nil {
		t.Fatal(err)
	}
	if _, err := users.Import(ctx, 1, input); err != trust.ErrUnauthorized {
		t.Fatal("revoked import", err)
	}
	if _, err := users.Rename(ctx, 1, "edit", user.ID, 1, "changed"); err != trust.ErrUnauthorized {
		t.Fatal("revoked edit", err)
	}
	reg, err := trust.OpenRegistry(filepath.Join(dir, "node.db"), "test", root.Public().(ed25519.PublicKey))
	if err != nil {
		t.Fatal(err)
	}
	defer reg.Close()
	for _, event := range events {
		if err := reg.ApplyMembership(context.Background(), event); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := reg.ResolveOwner(context.Background(), "a"); err != trust.ErrUnauthorized {
		t.Fatalf("after revoke: %v", err)
	}

	// Rehearse a replacement using a new identity and the surviving Authority.
	result, err := x509.MarshalPKIXPublicKey(key().Public())
	if err != nil {
		t.Fatal(err)
	}
	invoke("enroll", "-node", "b", "-version", "1", "-cert", filepath.Join(dir, "newleaf"), "-result", write("replacement", "PUBLIC KEY", result))
	reject("assign-catalog", "-node", "a", "-version", "1")
	reject("assign-catalog", "-node", "b", "-version", "1")
	transfer := []string{"-node", "b", "-version", "2"}
	reject("assign-catalog", transfer...)
	reject("assign-catalog", append(transfer, "-fenced-owner", "a")...)
	reject("assign-catalog", append(transfer, "-fenced-owner", "wrong", "-reconciled")...)
	transfer = append(transfer, "-fenced-owner", "a", "-reconciled")
	next := invoke("assign-catalog", transfer...)
	if !bytes.Equal(next, invoke("assign-catalog", transfer...)) {
		t.Fatal("transfer replay changed")
	}
	owner, n, err := trust.VerifyCatalogEpoch(strings.TrimSpace(string(next)), "test", root.Public().(ed25519.PublicKey))
	if err != nil || owner != "b" || n != 2 {
		t.Fatal(owner, n, err)
	}
	reject("assign-catalog", "-node", "b", "-version", "1")
	reissue := []string{"-grant", "new", "-node", "b", "-profile", "new-profile", "-subject", filepath.Join(dir, "subject"), "-ttl", "1h", "-role", "web-admin", "-scope", "create"}
	before := invoke("export-trust")
	for _, override := range [][]string{{"-node", "a"}, {"-role", "tma-user"}, {"-role", "mobile-user"}, {"-scope", "critical:create"}, {"-grant", "g"}} {
		reject("issue-grant", append(reissue, override...)...)
	}
	if !bytes.Equal(before, invoke("export-trust")) {
		t.Fatal("denied reissue changed signed history")
	}
	var replacement grantOutput
	if err := json.Unmarshal(invoke("issue-grant", reissue...), &replacement); err != nil || replacement.Revoked || replacement.Grant == "" {
		t.Fatal("invalid replacement", err)
	}
	restored, err := trust.OpenRegistry(filepath.Join(dir, "replacement.db"), "test", root.Public().(ed25519.PublicKey))
	if err != nil {
		t.Fatal(err)
	}
	defer restored.Close()
	if err := json.Unmarshal(invoke("export-trust"), &history); err != nil {
		t.Fatal(err)
	}
	for i, event := range history {
		if err := restored.ApplySigned(ctx, event); err != nil {
			t.Fatalf("restore event %d: %v", i, err)
		}
	}
	if _, err := restored.ResolveOwner(ctx, "a"); err != trust.ErrUnauthorized {
		t.Fatal("retired Owner restored", err)
	}
	if _, err := restored.ResolveOwner(ctx, "b"); err != nil {
		t.Fatal(err)
	}
	if _, _, revoked, err := restored.GrantRecord(ctx, "g"); err != nil || !revoked {
		t.Fatal("lost revocation", err)
	}
	if grant, _, revoked, err := restored.GrantRecord(ctx, "new"); err != nil || revoked || grant != replacement.Grant {
		t.Fatal("lost replacement grant", err)
	}

	commonGrant := []string{"-node", "b", "-catalog-epoch", "2", "-subject", filepath.Join(dir, "subject"), "-ttl", "1h"}
	const uid = "de305d54-75b4-431b-adb2-eb6b9e546014"
	for _, role := range []string{"desktop-admin", "web-admin"} {
		for _, scope := range []string{"list", "get", "create", "rename", "delete"} {
			id := role + "-" + scope
			flags := append(commonGrant, "-role", role, "-scope", scope, "-grant", id)
			if scope != "create" && scope != "list" {
				reject("issue-catalog-grant", flags...)
				flags = append(flags, "-user", uid)
			} else {
				reject("issue-catalog-grant", append(flags, "-user", uid)...)
			}
			for _, bad := range [][]string{{"-role", "tma-user"}, {"-role", "mobile-user"}, {"-scope", "critical:export"}, {"-profile", "p"}, {"-catalog-epoch", "1"}, {"-node", "a"}} {
				reject("issue-catalog-grant", append(flags, bad...)...)
			}
			var grant grantOutput
			if err := json.Unmarshal(invoke("issue-catalog-grant", flags...), &grant); err != nil {
				t.Fatal(err)
			}
			if err := restored.ApplySigned(ctx, grant.Event); err != nil {
				t.Fatal(err)
			}
			if ok, err := restored.GrantActive(ctx, "test", id, grant.Grant); err != nil || !ok {
				t.Fatal(err)
			}
			var revoke grantOutput
			if err := json.Unmarshal(invoke("revoke-grant", "-grant", id), &revoke); err != nil {
				t.Fatal(err)
			}
			if err := restored.ApplySigned(ctx, revoke.Event); err != nil {
				t.Fatal(err)
			}
			reject("issue-catalog-grant", flags...)
			if ok, err := restored.GrantActive(ctx, "test", id, grant.Grant); err != nil || ok {
				t.Fatal(err)
			}
		}
	}
}

func TestSyncGrantsFromNodeExportAndIdempotency(t *testing.T) {
	dir := t.TempDir()
	rootPub, rootPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(rootPriv)
	if err != nil {
		t.Fatal(err)
	}
	rootPath := filepath.Join(dir, "root.pem")
	if err := os.WriteFile(rootPath, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}), 0600); err != nil {
		t.Fatal(err)
	}
	common := []string{"-authority", rootPath, "-db", filepath.Join(dir, "offline.db"), "-cluster", "test"}
	fixed := time.Now()
	invoke := func(action string, flags ...string) []byte {
		t.Helper()
		var out bytes.Buffer
		if err := runAt(append(append([]string{action}, common...), flags...), &out, fixed); err != nil {
			t.Fatalf("%s: %v", action, err)
		}
		return out.Bytes()
	}
	reject := func(action string, flags ...string) {
		t.Helper()
		var out bytes.Buffer
		if err := runAt(append(append([]string{action}, common...), flags...), &out, fixed); err == nil {
			t.Fatalf("%s unexpectedly succeeded", action)
		}
	}
	invoke("init")
	key := func() ed25519.PrivateKey {
		_, k, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		return k
	}
	write := func(name, kind string, data []byte) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, pem.EncodeToMemory(&pem.Block{Type: kind, Bytes: data}), 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	tlsKey := key()
	leaf := &x509.Certificate{SerialNumber: big.NewInt(1), NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour)}
	leafDER, err := x509.CreateCertificate(rand.Reader, leaf, leaf, tlsKey.Public(), tlsKey)
	if err != nil {
		t.Fatal(err)
	}
	resultPub, err := x509.MarshalPKIXPublicKey(key().Public())
	if err != nil {
		t.Fatal(err)
	}
	invoke("enroll", "-node", "a", "-version", "1", "-cert", write("leaf", "CERTIFICATE", leafDER), "-result", write("result", "PUBLIC KEY", resultPub))

	ctx := context.Background()
	node, err := trust.OpenRegistry(filepath.Join(dir, "node-trust.db"), "test", rootPub)
	if err != nil {
		t.Fatal(err)
	}
	defer node.Close()
	var membership []string
	if err := json.Unmarshal(invoke("export"), &membership); err != nil {
		t.Fatal(err)
	}
	for _, event := range membership {
		if err := node.ApplyMembership(ctx, event); err != nil {
			t.Fatal(err)
		}
	}
	// Simulate Node-side approval issuing baseline grants directly into trust.db.
	if err := trust.IssueRegistrationBaselineGrants(ctx, node, rootPriv, "test", "reg-user", fixed, time.Hour); err != nil {
		t.Fatal(err)
	}
	events, err := node.GrantHistory(ctx)
	if err != nil || len(events) != len(trust.RegistrationBaselineActions) {
		t.Fatalf("node grant export: %d %v", len(events), err)
	}
	eventsFile := filepath.Join(dir, "node-grants.json")
	raw, _ := json.Marshal(events)
	if err := os.WriteFile(eventsFile, raw, 0600); err != nil {
		t.Fatal(err)
	}
	out := invoke("sync-grants", "-events", eventsFile)
	var summary struct{ Events int }
	if err := json.Unmarshal(out, &summary); err != nil || summary.Events != len(events) {
		t.Fatalf("sync summary: %s %v", out, err)
	}
	// Repeat sync is idempotent and changes no signed history.
	before := invoke("export-trust")
	invoke("sync-grants", "-events", eventsFile)
	if !bytes.Equal(before, invoke("export-trust")) {
		t.Fatal("repeated sync changed issuer history")
	}
	// New checkpoint passes because issuer and Node histories now match.
	fresh, err := trust.NewFreshness(node, "a", time.Minute, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	proof := strings.TrimSpace(string(invoke("checkpoint", "-node", "a", "-challenge", fresh.Challenge(), "-ttl", "30s")))
	if err := fresh.Accept(ctx, proof); err != nil {
		t.Fatalf("checkpoint after sync: %v", err)
	}

	// Tampered or foreign-cluster grant events are rejected.
	tampered := filepath.Join(dir, "tampered.json")
	tamperedEvents, _ := json.Marshal([]string{events[0] + "tamper"})
	if err := os.WriteFile(tampered, tamperedEvents, 0600); err != nil {
		t.Fatal(err)
	}
	reject("sync-grants", "-events", tampered)
	grantToken, err := trust.SignGrantV3(rootPriv, trust.GrantV3{
		Typ: trust.GrantV3Type, Cluster: "other", GrantID: "foreign-1", ActorID: "reg-x",
		OwnerID: "*", ProfileID: "*", Action: "self:profile:read", Role: "user",
		NotBefore: fixed.Unix(), NotAfter: fixed.Add(time.Hour).Unix(),
	})
	if err != nil {
		t.Fatal(err)
	}
	foreignEvent, err := trust.SignGrantEvent(rootPriv, "other", "foreign-1", 1, "issue", grantToken)
	if err != nil {
		t.Fatal(err)
	}
	foreign := filepath.Join(dir, "foreign.json")
	foreignEvents, _ := json.Marshal([]string{foreignEvent})
	if err := os.WriteFile(foreign, foreignEvents, 0600); err != nil {
		t.Fatal(err)
	}
	reject("sync-grants", "-events", foreign)
}
