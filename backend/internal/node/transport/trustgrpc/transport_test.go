package trustgrpc_test

import (
	"context"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"errors"
	"math/big"
	"net"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/OstKost/avari-cluster/backend/internal/lab/fakegate"
	"github.com/OstKost/avari-cluster/backend/internal/node/commands"
	"github.com/OstKost/avari-cluster/backend/internal/node/ownerresult"
	"github.com/OstKost/avari-cluster/backend/internal/node/profiles"
	"github.com/OstKost/avari-cluster/backend/internal/node/runtime"
	"github.com/OstKost/avari-cluster/backend/internal/node/storage"
	"github.com/OstKost/avari-cluster/backend/internal/node/transport/trustgrpc"
	"github.com/OstKost/avari-cluster/backend/internal/node/trust"
	jose "github.com/go-jose/go-jose/v4"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type membership struct{}

func (membership) PeerID(_ context.Context, cert *x509.Certificate) (string, error) {
	if cert.Subject.CommonName != "node-b" && cert.Subject.CommonName != "node-a" {
		return "", errors.New("not a member")
	}
	return cert.Subject.CommonName, nil
}

type certAuthority struct {
	cert *x509.Certificate
	key  *ecdsa.PrivateKey
	pool *x509.CertPool
}

func newCA(t *testing.T) certAuthority {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "test-ca"}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AddCert(cert)
	return certAuthority{cert: cert, key: key, pool: pool}
}
func (ca certAuthority) certificate(t *testing.T, name string, server bool) tls.Certificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tpl := &x509.Certificate{SerialNumber: big.NewInt(time.Now().UnixNano()), Subject: pkix.Name{CommonName: name}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), KeyUsage: x509.KeyUsageDigitalSignature}
	if server {
		tpl.DNSNames = []string{"localhost"}
		tpl.ExtKeyUsage = []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}
	} else {
		tpl.ExtKeyUsage = []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}
	}
	der, err := x509.CreateCertificate(rand.Reader, tpl, ca.cert, &key.PublicKey, ca.key)
	if err != nil {
		t.Fatal(err)
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
}
func signed(t *testing.T, key ed25519.PrivateKey, typ string, payload any) string {
	t.Helper()
	data, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.EdDSA, Key: key}, (&jose.SignerOptions{}).WithType(jose.ContentType(typ)))
	if err != nil {
		t.Fatal(err)
	}
	jws, err := signer.Sign(data)
	if err != nil {
		t.Fatal(err)
	}
	result, err := jws.CompactSerialize()
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func TestMutualTLSReplicationAndPeerAuthorization(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	root, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	subject, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	a, err := trust.OpenRegistry(filepath.Join(dir, "a.db"), "cluster-a", root)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	b, err := trust.OpenRegistry(filepath.Join(dir, "b.db"), "cluster-a", root)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	grant := signed(t, private, "avari-grant-v1", []any{"avari-grant-v1", "cluster-a", "grant-1", []byte(subject), "b", "p", "create", int64(1), int64(100)})
	issue := signed(t, private, "avari-grant-event-v1", []any{"avari-grant-event-v1", "cluster-a", "grant-1", uint64(1), "issue", grant})
	revoke := signed(t, private, "avari-grant-event-v1", []any{"avari-grant-event-v1", "cluster-a", "grant-1", uint64(2), "revoke", grant})
	if err := a.ApplySigned(ctx, issue); err != nil {
		t.Fatal(err)
	}
	if err := a.ApplySigned(ctx, revoke); err != nil {
		t.Fatal(err)
	}
	ca := newCA(t)
	serverCert := ca.certificate(t, "node-a", true)
	clientCert := ca.certificate(t, "node-b", false)
	server, err := trustgrpc.NewServer(&tls.Config{MinVersion: tls.VersionTLS13, ClientAuth: tls.RequireAndVerifyClientCert, ClientCAs: ca.pool, Certificates: []tls.Certificate{serverCert}}, a, emptySource{}, emptySource{}, membership{})
	if err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	go server.Serve(listener)
	defer server.Stop()
	client, err := trustgrpc.NewClient(listener.Addr().String(), &tls.Config{MinVersion: tls.VersionTLS13, ServerName: "localhost", RootCAs: ca.pool, Certificates: []tls.Certificate{clientCert}}, "node-a", membership{})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	cursor, err := trust.SyncEvents(ctx, client, b, 0, 1)
	if err != nil || cursor == 0 {
		t.Fatalf("issue cursor=%d err=%v", cursor, err)
	}
	active, err := b.GrantActive(ctx, "cluster-a", "grant-1", grant)
	if err != nil || !active {
		t.Fatalf("issue active=%v err=%v", active, err)
	}
	cursor, err = trust.SyncEvents(ctx, client, b, cursor, 1)
	if err != nil || cursor == 0 {
		t.Fatalf("revoke cursor=%d err=%v", cursor, err)
	}
	active, err = b.GrantActive(ctx, "cluster-a", "grant-1", grant)
	if err != nil || active {
		t.Fatalf("revoked active=%v err=%v", active, err)
	}
	unapproved := ca.certificate(t, "node-x", false)
	denied, err := trustgrpc.NewClient(listener.Addr().String(), &tls.Config{MinVersion: tls.VersionTLS13, ServerName: "localhost", RootCAs: ca.pool, Certificates: []tls.Certificate{unapproved}}, "node-a", membership{})
	if err != nil {
		t.Fatal(err)
	}
	defer denied.Close()
	if _, err := denied.ListSignedEvents(ctx, 0, 1); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("unapproved peer: %v", err)
	}
	wrongCA := newCA(t)
	unknown, err := trustgrpc.NewClient(listener.Addr().String(), &tls.Config{MinVersion: tls.VersionTLS13, ServerName: "localhost", RootCAs: ca.pool, Certificates: []tls.Certificate{wrongCA.certificate(t, "node-b", false)}}, "node-a", membership{})
	if err != nil {
		t.Fatal(err)
	}
	defer unknown.Close()
	if _, err := unknown.ListSignedEvents(ctx, 0, 1); err == nil {
		t.Fatal("untrusted client certificate accepted")
	}
}

func TestUnsafeTLSConfigurationsRejected(t *testing.T) {
	if _, err := trustgrpc.NewServer(&tls.Config{}, nil, nil, nil, membership{}); err == nil {
		t.Fatal("unsafe server config accepted")
	}
	if _, err := trustgrpc.NewClient("127.0.0.1:1", &tls.Config{InsecureSkipVerify: true}, "node-a", membership{}); err == nil {
		t.Fatal("unsafe client config accepted")
	}
	ca := newCA(t)
	config := &tls.Config{
		MinVersion:   tls.VersionTLS13,
		ClientAuth:   tls.RequireAndVerifyClientCert,
		ClientCAs:    ca.pool,
		Certificates: []tls.Certificate{ca.certificate(t, "node-a", true)},
		GetConfigForClient: func(*tls.ClientHelloInfo) (*tls.Config, error) {
			return &tls.Config{}, nil
		},
	}
	if _, err := trustgrpc.NewServer(config, emptySource{}, emptySource{}, emptySource{}, membership{}); err == nil {
		t.Fatal("configuration override accepted")
	}
}

type emptySource struct{}

func (emptySource) ListSignedEvents(context.Context, int64, int) ([]trust.SignedEvent, error) {
	return nil, nil
}

func (emptySource) ListPending(context.Context, string, int64, int) ([]commands.PendingCommand, error) {
	return nil, nil
}

func TestSignedCommandDeliveryToAuthenticatedOwner(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	root, authority, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	subject, signingKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	regA, err := trust.OpenRegistry(filepath.Join(dir, "trust-a.db"), "cluster-a", root)
	if err != nil {
		t.Fatal(err)
	}
	defer regA.Close()
	regB, err := trust.OpenRegistry(filepath.Join(dir, "trust-b.db"), "cluster-a", root)
	if err != nil {
		t.Fatal(err)
	}
	defer regB.Close()
	now := time.Now()
	grant := signed(t, authority, "avari-grant-v2", []any{"avari-grant-v2", "cluster-a", "grant-1", []byte(subject), "node-b", "p", "create", now.Unix() - 10, now.Unix() + 600, "desktop-admin"})
	issue := signed(t, authority, "avari-grant-event-v1", []any{"avari-grant-event-v1", "cluster-a", "grant-1", uint64(1), "issue", grant})
	if err := regA.ApplySigned(ctx, issue); err != nil {
		t.Fatal(err)
	}
	if err := regB.ApplySigned(ctx, issue); err != nil {
		t.Fatal(err)
	}
	va, err := trust.New("cluster-a", root, regA, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	vb, err := trust.New("cluster-a", root, regB, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	storeA, err := storage.Open(filepath.Join(dir, "node-a.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer storeA.Close()
	storeB, err := storage.Open(filepath.Join(dir, "node-b.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer storeB.Close()
	serviceA, err := commands.New("node-a", storeA, va)
	if err != nil {
		t.Fatal(err)
	}
	serviceB, err := commands.New("node-b", storeB, vb)
	if err != nil {
		t.Fatal(err)
	}
	cmd := profiles.Command{OperationID: "op", ProfileID: "p", OwnerID: "node-b", Protocol: "awg", Kind: profiles.Create}
	signature := signed(t, signingKey, "avari-command-v1", []any{"avari-command-v1", "cluster-a", "grant-1", "op", "p", "node-b", "awg", uint64(0), "create"})
	envelope, err := json.Marshal([]string{grant, signature})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := serviceA.Submit(ctx, cmd, envelope); err != nil {
		t.Fatal(err)
	}
	ca := newCA(t)
	serverCert := ca.certificate(t, "node-a", true)
	clientCert := ca.certificate(t, "node-b", false)
	address := startNodeA(t, ctx, dir, root, ca.cert.Raw, serverCert)
	cfg := &tls.Config{MinVersion: tls.VersionTLS13, ServerName: "localhost", RootCAs: ca.pool, Certificates: []tls.Certificate{clientCert}}
	client, err := trustgrpc.NewClient(address, cfg, "node-a", membership{})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	for range 2 {
		if cursor, err := commands.SyncPending(ctx, client, serviceB, "node-b", 0, 10); err != nil || cursor == 0 {
			t.Fatalf("cursor=%d err=%v", cursor, err)
		}
	}
	op, err := storeB.Get(ctx, "op")
	if err != nil || op.Status != storage.Applying {
		t.Fatalf("owner=%+v err=%v", op, err)
	}
	if _, err := client.ListPending(ctx, "node-c", 0, 10); err == nil {
		t.Fatal("different owner accepted")
	}
	wrongPeer, err := trustgrpc.NewClient(address, cfg, "node-b", membership{})
	if err != nil {
		t.Fatal(err)
	}
	defer wrongPeer.Close()
	if _, err := wrongPeer.ListPending(ctx, "node-b", 0, 10); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("wrong server identity: %v", err)
	}
	ownerPub, ownerPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	publisher, err := ownerresult.NewPublisher("cluster-a", "node-b", ownerPriv, storeB)
	if err != nil {
		t.Fatal(err)
	}
	ownerCert := ca.certificate(t, "node-b", true)
	ownerServer, err := trustgrpc.NewServer(&tls.Config{MinVersion: tls.VersionTLS13, ClientAuth: tls.RequireAndVerifyClientCert, ClientCAs: ca.pool, Certificates: []tls.Certificate{ownerCert}}, regB, storeB, publisher, membership{})
	if err != nil {
		t.Fatal(err)
	}
	ownerListener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ownerListener.Close()
	go ownerServer.Serve(ownerListener)
	defer ownerServer.Stop()
	reader, err := trustgrpc.NewClient(ownerListener.Addr().String(), &tls.Config{MinVersion: tls.VersionTLS13, ServerName: "localhost", RootCAs: ca.pool, Certificates: []tls.Certificate{ca.certificate(t, "node-a", false)}}, "node-b", membership{})
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	receiver, err := ownerresult.NewReceiver("cluster-a", staticOwnerKeys{key: ownerPub}, storeA)
	if err != nil {
		t.Fatal(err)
	}
	if err := receiver.Pull(ctx, reader, "node-b", "op"); err != nil {
		t.Fatal(err)
	}
	op, err = storeA.Get(ctx, "op")
	if err != nil || op.Status != storage.Applying {
		t.Fatalf("replica before runtime=%+v err=%v", op, err)
	}
	gate, err := fakegate.Open(filepath.Join(dir, "gate.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer gate.Close()
	reconciler := runtime.Reconciler{Store: storeB, Gate: gate, Guard: serviceB}
	if err := reconciler.Reconcile(ctx, "op"); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := receiver.Pull(ctx, reader, "node-b", "op"); err != nil {
			t.Fatal(err)
		}
	}
	for range 2 {
		if err := receiver.PullSnapshot(ctx, "node-b", reader, 16); err != nil {
			t.Fatal(err)
		}
	}
	if v, err := storeA.Confirmed(ctx, "node-b", cmd.ProfileID); err != nil || v.Version != 1 {
		t.Fatal(v, err)
	}
	op, err = storeA.Get(ctx, "op")
	if err != nil || op.Status != storage.Applied {
		t.Fatalf("replica after runtime=%+v err=%v", op, err)
	}
}

type staticOwnerKeys struct{ key ed25519.PublicKey }

func (k staticOwnerKeys) ResolveOwner(_ context.Context, id string) (ed25519.PublicKey, error) {
	if id != "node-b" {
		return nil, errors.New("unknown owner")
	}
	return k.key, nil
}

func (emptySource) Get(context.Context, string) (string, error) { return "", profiles.ErrNotFound }

func TestMembershipRevocationBlocksExistingTLSConnection(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	root, authority, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	ownerKey, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	registry, err := trust.OpenRegistry(filepath.Join(t.TempDir(), "trust.db"), "cluster-a", root)
	if err != nil {
		t.Fatal(err)
	}
	defer registry.Close()
	ca := newCA(t)
	serverCert := ca.certificate(t, "node-a", true)
	clientCert := ca.certificate(t, "node-b", false)
	parsed, err := x509.ParseCertificate(clientCert.Certificate[0])
	if err != nil {
		t.Fatal(err)
	}
	issue := signed(t, authority, "avari-node-event-v1", []any{"avari-node-event-v1", "cluster-a", "node-b", uint64(1), "enroll", parsed.RawSubjectPublicKeyInfo, []byte(ownerKey)})
	revoke := signed(t, authority, "avari-node-event-v1", []any{"avari-node-event-v1", "cluster-a", "node-b", uint64(2), "revoke", parsed.RawSubjectPublicKeyInfo, []byte(ownerKey)})
	if err := registry.ApplyMembership(ctx, issue); err != nil {
		t.Fatal(err)
	}
	server, err := trustgrpc.NewServer(&tls.Config{MinVersion: tls.VersionTLS13, ClientAuth: tls.RequireAndVerifyClientCert, ClientCAs: ca.pool, Certificates: []tls.Certificate{serverCert}}, registry, emptySource{}, emptySource{}, registry)
	if err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	go server.Serve(listener)
	defer server.Stop()
	client, err := trustgrpc.NewClient(listener.Addr().String(), &tls.Config{MinVersion: tls.VersionTLS13, ServerName: "localhost", RootCAs: ca.pool, Certificates: []tls.Certificate{clientCert}}, "node-a", membership{})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	if _, err := client.ListSignedEvents(ctx, 0, 1); err != nil {
		t.Fatal(err)
	}
	if err := registry.ApplyMembership(ctx, revoke); err != nil {
		t.Fatal(err)
	}
	if _, err := client.ListSignedEvents(ctx, 0, 1); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("revoked peer: %v", err)
	}
}

func TestLiveMembershipChange(t *testing.T) {
	t.Run("client-revoked", func(t *testing.T) { checkLiveMembership(t, false) })
	t.Run("server-rotated", func(t *testing.T) { checkLiveMembership(t, true) })
}
func checkLiveMembership(t *testing.T, rotateServer bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	check := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	ca := newCA(t)
	serverCert := ca.certificate(t, "node-a", true)
	old, current := ca.certificate(t, "node-b", false), ca.certificate(t, "node-b", false)
	root, key, e := ed25519.GenerateKey(rand.Reader)
	check(e)
	a, e := trust.OpenRegistry(filepath.Join(t.TempDir(), "a.db"), "cluster-a", root)
	check(e)
	defer a.Close()
	b, e := trust.OpenRegistry(filepath.Join(t.TempDir(), "b.db"), "cluster-a", root)
	check(e)
	defer b.Close()
	event := func(id string, cert tls.Certificate, result ed25519.PublicKey, version int, action string) {
		leaf, e := x509.ParseCertificate(cert.Certificate[0])
		check(e)
		token := signed(t, key, "avari-node-event-v1", []any{"avari-node-event-v1", "cluster-a", id, version, action, leaf.RawSubjectPublicKeyInfo, result})
		check(a.ApplyMembership(ctx, token))
		check(b.ApplyMembership(ctx, token))
	}
	resultA, _, e := ed25519.GenerateKey(rand.Reader)
	check(e)
	oldB, _, e := ed25519.GenerateKey(rand.Reader)
	check(e)
	newB, _, e := ed25519.GenerateKey(rand.Reader)
	check(e)
	event("node-a", serverCert, resultA, 1, "enroll")
	event("node-b", old, oldB, 1, "enroll")
	var handshakes atomic.Int32
	srv, e := trustgrpc.NewServer(&tls.Config{VerifyConnection: func(tls.ConnectionState) error { handshakes.Add(1); return nil }, MinVersion: tls.VersionTLS13, ClientAuth: tls.RequireAndVerifyClientCert, ClientCAs: ca.pool, Certificates: []tls.Certificate{serverCert}}, a, emptySource{}, emptySource{}, a)
	check(e)
	l, e := net.Listen("tcp", "127.0.0.1:0")
	check(e)
	go srv.Serve(l)
	defer srv.Stop()
	connect := func(pair tls.Certificate) *trustgrpc.Client {
		c, e := trustgrpc.NewClient(l.Addr().String(), &tls.Config{MinVersion: tls.VersionTLS13, ServerName: "localhost", RootCAs: ca.pool, Certificates: []tls.Certificate{pair}}, "node-a", b)
		check(e)
		_, e = c.ListSignedEvents(ctx, 0, 10)
		check(e)
		return c
	}
	denied := func(c *trustgrpc.Client) {
		t.Helper()
		if _, err := c.ListPending(ctx, "node-b", 0, 10); status.Code(err) != codes.PermissionDenied {
			t.Fatalf("pending: %v", err)
		}
		if _, err := c.GetOwnerResult(ctx, "node-a", "op"); status.Code(err) != codes.PermissionDenied {
			t.Fatalf("owner result: %v", err)
		}
		_, e := c.ListSignedEvents(ctx, 0, 10)
		if status.Code(e) != codes.PermissionDenied {
			t.Fatalf("expected permission denied, got %v", e)
		}
	}
	first := connect(old)
	defer first.Close()
	event("node-b", current, newB, 2, "rotate")
	denied(first)
	second := connect(current)
	defer second.Close()
	if _, err := second.GetOwnerResult(ctx, "node-a", "op"); !errors.Is(err, ownerresult.ErrNotReady) {
		t.Fatalf("current owner: %v", err)
	}
	if rotateServer {
		// A client must also reject the old server on a previously verified channel,
		// including a negative result that would otherwise be retried as Pending.
		rotatedA, _, e := ed25519.GenerateKey(rand.Reader)
		check(e)
		event("node-a", ca.certificate(t, "node-a", true), rotatedA, 2, "rotate")
	} else {
		event("node-b", current, newB, 3, "revoke")
	}
	denied(second)
	if n := handshakes.Load(); n != 2 {
		t.Fatalf("expected exactly two TLS handshakes, got %d", n)
	}
}

type metadataPendingSource struct {
	items []commands.PendingCommand
}

func (s metadataPendingSource) ListPending(context.Context, string, int64, int) ([]commands.PendingCommand, error) {
	return s.items, nil
}

func TestPendingCommandPreservesSessionMetadata(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	ca := newCA(t)
	serverCert := ca.certificate(t, "node-a", true)
	clientCert := ca.certificate(t, "node-b", false)
	cmd := profiles.Command{OperationID: "op-meta", ProfileID: "p-meta", OwnerID: "node-b", Protocol: "awg", Kind: profiles.Create, Name: "Laptop", Route: "Direct", UserID: "user-1", ServerID: "node-b"}
	source := metadataPendingSource{items: []commands.PendingCommand{{Cursor: 1, Command: cmd, Envelope: []byte("signed-envelope")}}}
	server, err := trustgrpc.NewServer(&tls.Config{MinVersion: tls.VersionTLS13, ClientAuth: tls.RequireAndVerifyClientCert, ClientCAs: ca.pool, Certificates: []tls.Certificate{serverCert}}, emptySource{}, source, emptySource{}, membership{})
	if err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	go server.Serve(listener)
	defer server.Stop()
	client, err := trustgrpc.NewClient(listener.Addr().String(), &tls.Config{MinVersion: tls.VersionTLS13, ServerName: "localhost", RootCAs: ca.pool, Certificates: []tls.Certificate{clientCert}}, "node-a", membership{})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	items, err := client.ListPending(ctx, "node-b", 0, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].Command != cmd {
		t.Fatalf("pending metadata lost: %+v", items)
	}
}
