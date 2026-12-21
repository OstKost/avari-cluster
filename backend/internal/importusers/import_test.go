package importusers_test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/OstKost/avari-cluster/backend/internal/importusers"
	"github.com/OstKost/avari-cluster/backend/internal/lab/fakegate"
	"github.com/OstKost/avari-cluster/backend/internal/node/auth/accounts"
	"github.com/OstKost/avari-cluster/backend/internal/node/catalog"
	"github.com/OstKost/avari-cluster/backend/internal/node/commands"
	"github.com/OstKost/avari-cluster/backend/internal/node/profiles"
	"github.com/OstKost/avari-cluster/backend/internal/node/storage"
	"github.com/OstKost/avari-cluster/backend/internal/node/trust"
	jose "github.com/go-jose/go-jose/v4"
)

type importAuth struct{}

func (importAuth) Verify(_ context.Context, _ profiles.Command, env []byte) error {
	if strings.HasPrefix(string(env), "import:") {
		return nil
	}
	return errors.New("denied")
}
func (importAuth) VerifyActor(ctx context.Context, cmd profiles.Command, env []byte) ([32]byte, error) {
	if err := (importAuth{}).Verify(ctx, cmd, env); err != nil {
		return [32]byte{}, err
	}
	return sha256.Sum256(env), nil
}

func signJWS(t *testing.T, key ed25519.PrivateKey, typ string, fields []any) string {
	t.Helper()
	payload, err := json.Marshal(fields)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.EdDSA, Key: key}, (&jose.SignerOptions{}).WithType(jose.ContentType(typ)))
	if err != nil {
		t.Fatal(err)
	}
	signed, err := signer.Sign(payload)
	if err != nil {
		t.Fatal(err)
	}
	token, err := signed.CompactSerialize()
	if err != nil {
		t.Fatal(err)
	}
	return token
}

func setup(t *testing.T) (*importusers.Service, *catalog.Catalog, *accounts.Store, *importusers.Store, *storage.Store, *fakegate.Gate) {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	rootPub, rootPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	reg, err := trust.OpenRegistry(filepath.Join(dir, "trust.db"), "lab", rootPub)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { reg.Close() })
	tlsPub, _, _ := ed25519.GenerateKey(rand.Reader)
	spki, err := x509.MarshalPKIXPublicKey(tlsPub)
	if err != nil {
		t.Fatal(err)
	}
	_, signingKey, _ := ed25519.GenerateKey(rand.Reader)
	enroll := signJWS(t, rootPriv, "avari-node-event-v1", []any{"avari-node-event-v1", "lab", "node-a", 1, "enroll", spki, []byte(signingKey.Public().(ed25519.PublicKey))})
	if err := reg.ApplyMembership(ctx, enroll); err != nil {
		t.Fatal(err)
	}
	cat, err := catalog.Open(ctx, reg, "node-a")
	if err != nil {
		t.Fatal(err)
	}
	epochToken := signJWS(t, rootPriv, "avari-catalog-epoch-v1", []any{"avari-catalog-epoch-v1", "lab", "node-a", 1})
	if err := cat.ApplyEpoch(ctx, epochToken); err != nil {
		t.Fatal(err)
	}
	acc, err := accounts.Open(filepath.Join(dir, "auth.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { acc.Close() })
	istore, err := importusers.OpenStore(filepath.Join(dir, "import.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { istore.Close() })
	nodeStore, err := storage.Open(filepath.Join(dir, "node.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { nodeStore.Close() })
	gate, err := fakegate.Open(filepath.Join(dir, "gate.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { gate.Close() })
	cmdService, err := commands.New("node-a", nodeStore, importAuth{})
	if err != nil {
		t.Fatal(err)
	}
	issuer := &importusers.NodeProfileIssuer{NodeID: "node-a", Store: nodeStore, Service: cmdService, Gate: gate}
	svc := &importusers.Service{Catalog: cat, Accounts: acc, Store: istore, Issuer: issuer, Protocol: "awg"}
	return svc, cat, acc, istore, nodeStore, gate
}

func TestSyntheticImportRehearsal(t *testing.T) {
	ctx := context.Background()
	svc, cat, acc, istore, nodeStore, gate := setup(t)
	export1 := `[
		{"source":"avari-keys","legacy_user_id":"old-1","name":"Alice","login":"alice","telegram_user_id":1001},
		{"source":"avari-keys","legacy_user_id":"old-1","name":"Alice","login":"alice","telegram_user_id":1001},
		{"source":"avari-keys","legacy_user_id":"old-2","name":"Bob","login":"bob"},
		{"source":"avari-keys","legacy_user_id":"old-3","name":"Carol","login":"alice"},
		{"source":"avari-keys","legacy_user_id":"old-4","name":"Mallory","profiles":["legacy-profile"],"credentials":"secret-value"},
		{"source":"avari-keys","legacy_user_id":"old-5","login":"noname"}
	]`
	report, err := svc.DryRun(ctx, 1, []byte(export1))
	if err != nil {
		t.Fatal(err)
	}
	if report.Counts[importusers.StatusNew] != 2 || report.Counts[importusers.StatusDuplicate] != 1 || report.Counts[importusers.StatusConflict] != 1 || report.Counts[importusers.StatusInvalid] != 2 {
		t.Fatalf("dry-run counts: %+v", report.Counts)
	}
	// Dry-run must not mutate catalog, accounts, bindings or issue profiles.
	if _, exists, err := cat.LookupImport(ctx, "avari-keys", "old-1"); err != nil || exists {
		t.Fatalf("dry-run mutated catalog: %v %v", exists, err)
	}
	if _, err := acc.FindByLogin(ctx, "alice"); !errors.Is(err, accounts.ErrNotFound) {
		t.Fatalf("dry-run created account: %v", err)
	}
	if n, _ := istore.BatchCount(ctx); n != 0 {
		t.Fatalf("dry-run saved batch: %d", n)
	}
	// Invalid and unresolved conflicts fail closed by default.
	if _, err := svc.Apply(ctx, 1, []byte(export1), importusers.ApplyOptions{}); !errors.Is(err, importusers.ErrInvalid) {
		t.Fatalf("expected invalid rejection: %v", err)
	}
	if _, err := svc.Apply(ctx, 1, []byte(export1), importusers.ApplyOptions{SkipInvalid: true}); !errors.Is(err, importusers.ErrConflict) {
		t.Fatalf("expected conflict rejection: %v", err)
	}
	// Explicit resolution: skip invalid/conflicting rows, keep existing on conflict.
	applied, err := svc.Apply(ctx, 1, []byte(export1), importusers.ApplyOptions{SkipInvalid: true, KeepExistingOnConflict: true, IssueProfile: true})
	if err != nil || !applied.Applied {
		t.Fatalf("apply: %+v %v", applied, err)
	}
	aliceAcc, err := acc.FindByLogin(ctx, "alice")
	if err != nil || aliceAcc.Role != "user" || aliceAcc.TelegramUserID != 1001 || aliceAcc.PasswordHash != "" {
		t.Fatalf("alice account: %+v %v", aliceAcc, err)
	}
	if _, err := acc.FindByLogin(ctx, "bob"); err != nil {
		t.Fatal(err)
	}
	if _, err := acc.FindByLogin(ctx, "noname"); !errors.Is(err, accounts.ErrNotFound) {
		t.Fatalf("invalid row imported account: %v", err)
	}
	aliceLookup, exists, err := cat.LookupImport(ctx, "avari-keys", "old-1")
	if err != nil || !exists || aliceLookup.User.Name != "Alice" {
		t.Fatalf("catalog alice: %+v %v %v", aliceLookup, exists, err)
	}
	if _, exists, _ := cat.LookupImport(ctx, "avari-keys", "old-4"); exists {
		t.Fatal("extra-field row imported")
	}
	aliceBinding, ok, err := istore.GetBinding(ctx, "avari-keys", "old-1")
	if err != nil || !ok || aliceBinding.ProfileID == "" || aliceBinding.CatalogUserID != aliceLookup.User.ID {
		t.Fatalf("alice binding: %+v %v %v", aliceBinding, ok, err)
	}
	op, err := nodeStore.Get(ctx, "imp-"+hashPrefix("avari-keys", "old-1"))
	if err != nil || op.Status != storage.Applied || op.Command.ProfileID != aliceBinding.ProfileID || op.Command.Protocol != "awg" {
		t.Fatalf("alice profile operation: %+v %v", op, err)
	}
	actual, err := gate.Observe(ctx, aliceBinding.ProfileID)
	if err != nil || actual == nil || actual.ID != aliceBinding.ProfileID || actual.OwnerID != "node-a" || actual.Version != 1 {
		t.Fatalf("issued profile not observed in FakeGate: %+v %v", actual, err)
	}
	// Second import: existing, renamed conflict, new user; no duplicate profile.
	export2 := `[
		{"source":"avari-keys","legacy_user_id":"old-1","name":"Alice","login":"alice","telegram_user_id":1001},
		{"source":"avari-keys","legacy_user_id":"old-2","name":"Bobby","login":"bob"},
		{"source":"avari-keys","legacy_user_id":"old-6","name":"Dave","login":"dave"}
	]`
	report2, err := svc.DryRun(ctx, 1, []byte(export2))
	if err != nil {
		t.Fatal(err)
	}
	if report2.Counts[importusers.StatusExisting] != 1 || report2.Counts[importusers.StatusConflict] != 1 || report2.Counts[importusers.StatusNew] != 1 {
		t.Fatalf("second dry-run: %+v", report2.Counts)
	}
	applied2, err := svc.Apply(ctx, 1, []byte(export2), importusers.ApplyOptions{SkipInvalid: true, KeepExistingOnConflict: true, IssueProfile: true})
	if err != nil || !applied2.Applied {
		t.Fatalf("second apply: %+v %v", applied2, err)
	}
	bobLookup, _, _ := cat.LookupImport(ctx, "avari-keys", "old-2")
	if bobLookup.User.Name != "Bob" {
		t.Fatalf("conflict resolution overwrote existing name: %+v", bobLookup)
	}
	aliceBinding2, _, _ := istore.GetBinding(ctx, "avari-keys", "old-1")
	if aliceBinding2.ProfileID != aliceBinding.ProfileID {
		t.Fatalf("repeat import issued a new profile: %s != %s", aliceBinding2.ProfileID, aliceBinding.ProfileID)
	}
	// Third repeat is idempotent for profile issuance and catalog.
	applied3, err := svc.Apply(ctx, 1, []byte(export2), importusers.ApplyOptions{SkipInvalid: true, KeepExistingOnConflict: true, IssueProfile: true})
	if err != nil || !applied3.Applied {
		t.Fatalf("repeat apply: %+v %v", applied3, err)
	}
	aliceBinding3, _, _ := istore.GetBinding(ctx, "avari-keys", "old-1")
	if aliceBinding3.ProfileID != aliceBinding.ProfileID {
		t.Fatal("repeat import changed profile")
	}
	if n, _ := istore.BatchCount(ctx); n != 3 {
		t.Fatalf("batch audit count=%d", n)
	}
	last, err := istore.LastBatch(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(last, "secret-value") || strings.Contains(last, "legacy-profile") {
		t.Fatalf("forbidden legacy data leaked into audit: %s", last)
	}
	// Account binding resolves the imported Telegram identity.
	tgAcc, err := acc.FindByTelegramID(ctx, 1001)
	if err != nil || tgAcc.ActorID != aliceAcc.ActorID {
		t.Fatalf("telegram binding: %+v %v", tgAcc, err)
	}
}

func hashPrefix(source, legacy string) string {
	sum := sha256.Sum256([]byte(source + "\x00" + legacy))
	const hexdigits = "0123456789abcdef"
	out := make([]byte, 32)
	for i := 0; i < 16; i++ {
		out[i*2] = hexdigits[sum[i]>>4]
		out[i*2+1] = hexdigits[sum[i]&0xf]
	}
	return string(out)
}
