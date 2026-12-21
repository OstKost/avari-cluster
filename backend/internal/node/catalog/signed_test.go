package catalog

import (
	"crypto/ed25519"
	"crypto/x509"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/OstKost/avari-cluster/backend/internal/node/trust"
	jose "github.com/go-jose/go-jose/v4"
)

func TestSignedCatalogQueue(t *testing.T) {
	ctx := t.Context()
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	key := func() ed25519.PrivateKey { _, k, e := ed25519.GenerateKey(nil); check(e); return k }
	root, actor := key(), key()
	encode := func(v any) []byte { b, e := json.Marshal(v); check(e); return b }
	sign := func(k ed25519.PrivateKey, typ string, fields ...any) string {
		signer, e := jose.NewSigner(jose.SigningKey{Algorithm: jose.EdDSA, Key: k}, (&jose.SignerOptions{}).WithType(jose.ContentType(typ)))
		check(e)
		msg, e := signer.Sign(encode(append([]any{typ, "lab"}, fields...)))
		check(e)
		token, e := msg.CompactSerialize()
		check(e)
		return token
	}
	path := filepath.Join(t.TempDir(), "trust.db")
	open := func() (*trust.SignedRegistry, *Catalog) {
		reg, e := trust.OpenRegistry(path, "lab", root.Public().(ed25519.PublicKey))
		check(e)
		t.Cleanup(func() { reg.Close() })
		c, e := Open(ctx, reg, "a")
		check(e)
		return reg, c
	}
	reg, c := open()
	ownerKey := key()
	spki, e := x509.MarshalPKIXPublicKey(key().Public())
	check(e)
	check(reg.ApplyMembership(ctx, sign(root, "avari-node-event-v1", "a", 1, "enroll", spki, ownerKey.Public())))
	check(c.ApplyEpoch(ctx, decision(t, root, "lab", "a", 1)))
	const event = "avari-grant-event-v1"
	issue := func(cmd trust.CatalogCommand) ([]byte, string) {
		now := time.Now().Unix()
		grantID := "grant-" + cmd.Operation
		grant := sign(root, trust.CatalogGrantType, grantID, actor.Public(), cmd.Owner, cmd.Epoch, cmd.User, cmd.Action, now-1, now+600, "web-admin")
		check(reg.ApplySigned(ctx, sign(root, event, grantID, 1, "issue", grant)))
		sig := sign(actor, "avari-catalog-command-v1", grantID, cmd.Operation, cmd.Owner, cmd.Epoch, cmd.Action, cmd.User, cmd.Expected, cmd.Name)
		return encode([]string{grant, sig}), grant
	}
	create := trust.CatalogCommand{Owner: "a", Epoch: 1, Operation: "create", Action: "create", Name: "Ana"}
	envelope, createGrant := issue(create)
	const typ = "avari-catalog-command-v1"
	for _, proof := range []string{
		sign(key(), typ, "grant-create", "create", "a", 1, "create", "", 0, "Ana"),
		sign(actor, typ, "other", "create", "a", 1, "create", "", 0, "Ana"),
		sign(actor, typ, "grant-create", "create", "a", 2, "create", "", 0, "Ana"),
		sign(actor, typ, "grant-create", "create", "a", 1, "create", "", 1, "Ana"),
		sign(actor, typ, "grant-create", "create", "a", 1, "delete", "", 0, "Ana"),
	} {
		if err := c.AcceptSigned(ctx, create, encode([]string{createGrant, proof})); !errors.Is(err, trust.ErrUnauthorized) {
			t.Fatal("invalid proof accepted", err)
		}
	}
	changed := create
	changed.Operation = "substituted"
	if err := c.AcceptSigned(ctx, changed, envelope); !errors.Is(err, trust.ErrUnauthorized) {
		t.Fatal("unbound operation", err)
	}
	changed = create
	changed.Name = "different"
	if err := c.AcceptSigned(ctx, changed, envelope); !errors.Is(err, trust.ErrUnauthorized) {
		t.Fatal(err)
	}
	peer, err := Open(ctx, reg, "b")
	check(err)
	if err := peer.AcceptSigned(ctx, create, envelope); !errors.Is(err, trust.ErrUnauthorized) {
		t.Fatal(err)
	}
	peerKey, err := x509.MarshalPKIXPublicKey(key().Public())
	check(err)
	check(reg.ApplyMembership(ctx, sign(root, "avari-node-event-v1", "b", 1, "enroll", peerKey, key().Public())))
	check(peer.AcceptSigned(ctx, create, envelope))
	pending, err := peer.Operation(ctx, "create")
	check(err)
	if pending != (Decision{Status: "AcceptedLocally"}) {
		t.Fatal(pending)
	}
	if _, err := peer.Operation(ctx, "unknown"); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	if err := peer.AcceptSigned(ctx, create, append(envelope, ' ')); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	if _, err := c.Create(ctx, 1, "create", "Ana"); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	if _, err := peer.Decide(ctx, "create"); !errors.Is(err, ErrEpoch) {
		t.Fatal(err)
	}
	remoteReg, err := trust.OpenRegistry(filepath.Join(t.TempDir(), "owner.db"), "lab", root.Public().(ed25519.PublicKey))
	check(err)
	defer remoteReg.Close()
	history, err := reg.TrustHistory(ctx)
	check(err)
	for _, event := range history {
		check(remoteReg.ApplySigned(ctx, event))
	}
	remote, err := Open(ctx, remoteReg, "a")
	check(err)
	check(remote.ApplyEpoch(ctx, decision(t, root, "lab", "a", 1)))
	if _, err := peer.PendingForOwner(ctx, "b", "", 1); !errors.Is(err, ErrEpoch) {
		t.Fatal(err)
	}
	page, upper, err := peer.PendingWindow(ctx, "a", "", 0, 1)
	check(err)
	if len(page) != 1 || page[0].Operation != "create" {
		t.Fatal("missing intent")
	}
	if err := peer.AcceptForwarded(ctx, page[0].Envelope); !errors.Is(err, trust.ErrUnauthorized) {
		t.Fatal(err)
	}
	check(remote.AcceptForwarded(ctx, page[0].Envelope))
	check(remote.AcceptForwarded(ctx, page[0].Envelope))
	remoteResult, err := remote.Decide(ctx, "create")
	check(err)
	if remoteResult.Status != "Applied" || remoteResult.ID == "" {
		t.Fatal(remoteResult)
	}
	newCommand := create
	newCommand.Operation = "later"
	newEnvelope, _ := issue(newCommand)
	check(peer.AcceptSigned(ctx, newCommand, newEnvelope))
	tail, _, err := peer.PendingWindow(ctx, "a", page[0].Operation, upper, 1)
	check(err)
	if len(tail) != 0 {
		t.Fatal("window included a newly inserted intent")
	}
	check(reg.Close())
	reg, c = open()
	peer, err = Open(ctx, reg, "b")
	check(err)
	check(c.AcceptSigned(ctx, create, envelope))
	_, err = c.db.Exec("CREATE TRIGGER fail_decision BEFORE UPDATE ON catalog_commands BEGIN SELECT RAISE(ABORT,'synthetic'); END")
	check(err)
	if _, err := c.Decide(ctx, "create"); err == nil {
		t.Fatal("missing terminal record")
	}
	var count int
	check(c.db.QueryRow("SELECT (SELECT count(*) FROM catalog_edits)+(SELECT count(*) FROM catalog_users)").Scan(&count))
	if count != 0 {
		t.Fatal("partial commit")
	}
	_, err = c.db.Exec("DROP TRIGGER fail_decision")
	check(err)
	result, err := c.Decide(ctx, "create")
	check(err)
	if result.Status != "Applied" || result.ID == "" || result.Version != 1 {
		t.Fatal(result)
	}
	replica, err := trust.OpenRegistry(filepath.Join(t.TempDir(), "replica.db"), "lab", root.Public().(ed25519.PublicKey))
	check(err)
	defer replica.Close()
	history, err := reg.TrustHistory(ctx)
	check(err)
	for _, event := range history {
		check(replica.ApplySigned(ctx, event))
	}
	receiver, err := Open(ctx, replica, "b")
	check(err)
	check(receiver.ApplyEpoch(ctx, decision(t, root, "lab", "a", 1)))
	check(receiver.AcceptSigned(ctx, create, envelope))
	token, err := c.PublishReceipt(ctx, "create", ownerKey)
	check(err)
	if err := receiver.ImportReceipt(ctx, "create", token+"!"); !errors.Is(err, trust.ErrUnauthorized) {
		t.Fatal(err)
	}
	check(receiver.ImportReceipt(ctx, "create", token))
	check(receiver.ImportReceipt(ctx, "create", token))
	receipt, err := receiver.Operation(ctx, "create")
	check(err)
	if receipt != result {
		t.Fatal(receipt)
	}
	check(receiver.ApplyEpoch(ctx, decision(t, root, "lab", "b", 2)))
	if err := receiver.ImportReceipt(ctx, "create", token); !errors.Is(err, ErrEpoch) {
		t.Fatal(err)
	}
	again, err := c.Operation(ctx, "create")
	check(err)
	if again != result {
		t.Fatal(again)
	}
	rename := trust.CatalogCommand{Owner: "a", Epoch: 1, Operation: "edit", Action: "rename", Name: "Eva", User: result.ID, Expected: 1}
	edit, _ := issue(rename)
	check(c.AcceptSigned(ctx, rename, edit))
	remove := trust.CatalogCommand{Owner: "a", Epoch: 1, Operation: "delete", Action: "delete", User: result.ID, Expected: 1}
	stale, _ := issue(remove)
	check(c.AcceptSigned(ctx, remove, stale))
	updated, err := c.Decide(ctx, "edit")
	check(err)
	if updated.Status != "Applied" || updated.Version != 2 {
		t.Fatal(updated)
	}
	conflict, err := c.Decide(ctx, "delete")
	check(err)
	if conflict.Status != "Conflict" || conflict.ID != "" {
		t.Fatal(conflict)
	}
	remove.Expected = 2
	remove.Operation = "revoked"
	denied, grant := issue(remove)
	check(c.AcceptSigned(ctx, remove, denied))
	check(reg.ApplySigned(ctx, sign(root, event, "grant-revoked", 2, "revoke", grant)))
	rejected, err := c.Decide(ctx, "revoked")
	check(err)
	if rejected.Status != "Rejected" || rejected.ID != "" {
		t.Fatal(rejected)
	}
	remove.Operation = "final"
	final, _ := issue(remove)
	check(c.AcceptSigned(ctx, remove, final))
	deleted, err := c.Decide(ctx, "final")
	check(err)
	if deleted.Status != "Applied" || deleted.Version != 3 {
		t.Fatal(deleted)
	}

	create.Operation = "late"
	late, _ := issue(create)
	check(c.AcceptSigned(ctx, create, late))
	check(c.ApplyEpoch(ctx, decision(t, root, "lab", "b", 2)))
	if _, err := c.Decide(ctx, "late"); !errors.Is(err, ErrEpoch) {
		t.Fatal(err)
	}
	if _, err := peer.Decide(ctx, "late"); !errors.Is(err, ErrEpoch) {
		t.Fatal(err)
	}
}
