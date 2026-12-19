package trustgrpc_test

import (
	"bufio"
	"context"
	"crypto/ed25519"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/OstKost/avari-cluster/backend/internal/node/storage"
	"github.com/OstKost/avari-cluster/backend/internal/node/transport/trustgrpc"
	"github.com/OstKost/avari-cluster/backend/internal/node/trust"
)

// Only synthetic test material travels over the child's private stdin pipe.
type nodeAFixture struct {
	Dir           string
	Root          ed25519.PublicKey
	CA, Cert, Key []byte
}

func startNodeA(t *testing.T, ctx context.Context, dir string, root ed25519.PublicKey, ca []byte, cert tls.Certificate) string {
	t.Helper()
	key, err := x509.MarshalPKCS8PrivateKey(cert.PrivateKey)
	if err != nil {
		t.Fatal(err)
	}
	child := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestNodeAServerProcess$")
	child.Env = append(os.Environ(), "AVARI_TEST_NODE_A=1")
	child.Stderr = os.Stderr
	input, err := child.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	output, err := child.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { input.Close(); child.Wait() })
	if err := json.NewEncoder(input).Encode(nodeAFixture{dir, root, ca, cert.Certificate[0], key}); err != nil {
		t.Fatal(err)
	}
	scanner := bufio.NewScanner(output)
	if !scanner.Scan() {
		t.Fatalf("node A failed before listening: %v", scanner.Err())
	}
	address := scanner.Text()
	if _, _, err := net.SplitHostPort(address); err != nil {
		t.Fatal(err)
	}
	return address
}

func TestNodeAServerProcess(t *testing.T) {
	if os.Getenv("AVARI_TEST_NODE_A") != "1" {
		t.Skip("child of signed delivery test")
	}
	var f nodeAFixture
	if err := json.NewDecoder(os.Stdin).Decode(&f); err != nil {
		t.Fatal(err)
	}
	ca, err := x509.ParseCertificate(f.CA)
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AddCert(ca)
	key, err := x509.ParsePKCS8PrivateKey(f.Key)
	if err != nil {
		t.Fatal(err)
	}
	registry, err := trust.OpenRegistry(filepath.Join(f.Dir, "trust-a.db"), "cluster-a", f.Root)
	if err != nil {
		t.Fatal(err)
	}
	defer registry.Close()
	store, err := storage.Open(filepath.Join(f.Dir, "node-a.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	cfg := &tls.Config{MinVersion: tls.VersionTLS13, ClientAuth: tls.RequireAndVerifyClientCert, ClientCAs: pool, Certificates: []tls.Certificate{{Certificate: [][]byte{f.Cert}, PrivateKey: key}}}
	server, err := trustgrpc.NewServer(cfg, registry, store, emptySource{}, membership{})
	if err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	fmt.Println(listener.Addr())
	if err := server.Serve(listener); err != nil {
		t.Fatal(err)
	}
}
