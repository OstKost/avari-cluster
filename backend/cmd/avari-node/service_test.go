package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"filippo.io/age"
	"github.com/go-jose/go-jose/v4"
)

// Generate disposable inputs inside the offline guest. Only Node's own
// credentials and public trust inputs are installed under /etc/avari-node.
func TestServiceFixture(t *testing.T) {
	if os.Getenv("AVARI_SERVICE_FIXTURE") != "yes" {
		t.Skip("guest only")
	}
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	write := func(name string, v []byte) {
		t.Helper()
		f, err := os.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		check(err)
		_, err = f.Write(v)
		check(err)
		check(f.Close())
	}
	encode := func(v any) []byte { b, e := json.Marshal(v); check(e); return b }
	key := func(name string) ed25519.PrivateKey {
		_, k, e := ed25519.GenerateKey(rand.Reader)
		check(e)
		der, e := x509.MarshalPKCS8PrivateKey(k)
		check(e)
		write(name+".key", pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))
		pub, e := x509.MarshalPKIXPublicKey(k.Public())
		check(e)
		write(name+".pub", pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: pub}))
		return k
	}
	recovery, err := age.GenerateX25519Identity()
	check(err)
	write("recovery.key", []byte(recovery.String()))
	write("recipient", []byte(recovery.Recipient().String()))
	caKey, root, user := key("ca"), key("root"), key("actor")
	key("result")
	now := time.Now()
	ca := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "lab"}, IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign, NotBefore: now.Add(-time.Hour), NotAfter: now.Add(time.Hour)}
	for i, name := range []string{"ca", "node", "operator"} {
		tpl, k := ca, caKey
		if i != 0 {
			k = key(name)
			tpl = &x509.Certificate{SerialNumber: big.NewInt(int64(i + 1)), Subject: pkix.Name{CommonName: name}, DNSNames: []string{"localhost"}, KeyUsage: x509.KeyUsageDigitalSignature, NotBefore: ca.NotBefore, NotAfter: ca.NotAfter}
		}
		der, e := x509.CreateCertificate(rand.Reader, tpl, ca, k.Public(), caKey)
		check(e)
		if i == 0 {
			// Use the encoded CA's generated SubjectKeyId for leaf AuthorityKeyId.
			ca, e = x509.ParseCertificate(der)
			check(e)
		}
		write(name+".crt", pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
	}
	invoke := func(action string, extra ...string) string {
		args := []string{action, "-db", "offline.db", "-cluster", "lab", "-authority", "root.key"}
		out, e := exec.Command("./avari-membership", append(args, extra...)...).Output()
		if e != nil {
			t.Fatal(action, e)
		}
		return strings.TrimSpace(string(out))
	}
	invoke("init")
	member := invoke("enroll", "-node", "b", "-version", "1", "-cert", "node.crt", "-result", "result.pub")
	var grant struct{ Grant, Event string }
	check(json.Unmarshal([]byte(invoke("issue-grant", "-grant", "g", "-node", "b", "-profile", "p", "-role", "web-admin", "-scope", "create", "-subject", "actor.pub", "-ttl", "10m")), &grant))
	var removal struct{ Grant, Event string }
	check(json.Unmarshal([]byte(invoke("issue-grant", "-grant", "remove", "-node", "b", "-profile", "p", "-role", "web-admin", "-scope", "revoke", "-subject", "actor.pub", "-ttl", "10m")), &removal))
	path := func(name string) string { return filepath.Join("/etc/avari-node", name) }
	write("node.json", encode(config{TrustMaxAge: "1m", Cluster: "lab", Node: "b", Root: root.Public().(ed25519.PublicKey), DataDir: "/var/lib/avari-node", HTTPS: "127.0.0.1:28443", GRPC: "127.0.0.1:28444", Socket: "/run/avari-runtime/runtime.sock", PeerCA: path("ca.crt"), OperatorCA: path("ca.crt"), OperatorCert: path("operator.crt"), Certificate: path("node.crt"), TLSKey: path("node.key"), SigningKey: path("result.key"), Membership: []string{member}, Grants: []string{grant.Event, removal.Event}}))
	const typ = "avari-command-v1"
	signer, e := jose.NewSigner(jose.SigningKey{Algorithm: jose.EdDSA, Key: user}, (&jose.SignerOptions{}).WithType(typ))
	check(e)
	signed, e := signer.Sign(encode([]any{typ, "lab", "g", "op", "p", "b", "mieru", 0, "create"}))
	check(e)
	sig, e := signed.CompactSerialize()
	check(e)
	write("create.json", encode(map[string]any{"operation_id": "op", "profile_id": "p", "owner_id": "b", "protocol": "mieru", "envelope": encode([]string{grant.Grant, sig})}))

	signed, e = signer.Sign(encode([]any{typ, "lab", "remove", "del", "p", "b", "", 1, "revoke"}))
	check(e)
	sig, e = signed.CompactSerialize()
	check(e)
	write("revoke.json", encode(map[string]any{"operation_id": "del", "owner_id": "b", "expected_version": 1, "envelope": encode([]string{removal.Grant, sig})}))
}
