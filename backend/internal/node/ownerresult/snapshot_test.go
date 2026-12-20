package ownerresult_test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"path/filepath"
	"testing"

	"github.com/OstKost/avari-cluster/backend/internal/node/ownerresult"
	"github.com/OstKost/avari-cluster/backend/internal/node/profiles"
	"github.com/OstKost/avari-cluster/backend/internal/node/storage"
)

type fixedPage string

func (f fixedPage) GetSnapshot(context.Context, int64, int) (string, error) { return string(f), nil }
func TestSnapshotProof(t *testing.T) {
	ctx := context.Background()
	check := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	open := func() *storage.Store {
		db, e := storage.Open(filepath.Join(t.TempDir(), "node.db"))
		check(e)
		t.Cleanup(func() { db.Close() })
		return db
	}
	owner, replica := open(), open()
	pub, priv, e := ed25519.GenerateKey(rand.Reader)
	check(e)
	signer, e := ownerresult.NewPublisher("lab", "b", priv, owner)
	check(e)
	keys := &ownerKeys{id: "b", key: pub, active: true}
	receiver, e := ownerresult.NewReceiver("lab", keys, replica)
	check(e)
	apply := func(cmd profiles.Command) {
		_, e := owner.Accept(ctx, cmd)
		check(e)
		d, e := owner.Decide(ctx, "b", cmd.OperationID)
		check(e)
		check(owner.ConfirmRuntime(ctx, cmd.OperationID, *d.Profile))
	}
	apply(profiles.Command{OperationID: "one", ProfileID: "p", OwnerID: "b", Kind: profiles.Create, Protocol: "awg"})
	apply(profiles.Command{OperationID: "two", ProfileID: "p", OwnerID: "b", Kind: profiles.Revoke, ExpectedVersion: 1})
	page, e := owner.Snapshot(ctx, "b", 0, 16)
	check(e)
	if len(page.Rows) != 1 || !page.Rows[0].Profile.Revoked || page.Head != 2 {
		t.Fatal(page)
	}
	token, e := signer.GetSnapshot(ctx, 0, 16)
	check(e)
	bad := func(r *ownerresult.Receiver, source fixedPage) {
		t.Helper()
		if r.PullSnapshot(ctx, "b", source, 16) == nil {
			t.Fatal("invalid snapshot accepted")
		}
	}
	wrong, e := ownerresult.NewReceiver("other", keys, replica)
	check(e)
	bad(wrong, fixedPage(token))
	if receiver.PullSnapshot(ctx, "b", fixedPage(token), 1) == nil {
		t.Fatal("wrong limit accepted")
	}
	if receiver.PullSnapshot(ctx, "other", fixedPage(token), 16) == nil {
		t.Fatal("wrong owner accepted")
	}
	bad(receiver, fixedPage(token+"x"))
	keys.active = false
	bad(receiver, fixedPage(token))
	keys.active = true
	n, e := replica.SnapshotCursor(ctx, "b")
	check(e)
	if n != 0 {
		t.Fatal(n)
	}
	check(receiver.PullSnapshot(ctx, "b", signer, 16))
	bad(receiver, fixedPage(token))
	check(receiver.PullSnapshot(ctx, "b", signer, 16))
	v, e := replica.Confirmed(ctx, "b", "p")
	check(e)
	if !v.Revoked || v.Version != 2 {
		t.Fatal(v)
	}
}
