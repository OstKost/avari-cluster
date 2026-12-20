// avari-membership is an offline operator tool for the experimental local cluster.
// Keep the authority key and the issuance database off the nodes.
package main

import (
	"context"
	"crypto/ed25519"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"time"

	"github.com/OstKost/avari-cluster/backend/internal/node/trust"
	"github.com/go-jose/go-jose/v4"
)

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		log.Fatal(err)
	}
}

func read(path, kind string) ([]byte, error) {
	f, e := os.Open(path)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	if kind == "PRIVATE KEY" {
		info, e := f.Stat()
		if e != nil {
			return nil, e
		}
		if !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
			return nil, errors.New("authority key must be a private regular file")
		}
	}
	b, e := io.ReadAll(io.LimitReader(f, 65537))
	if e != nil {
		return nil, e
	}
	block, rest := pem.Decode(b)
	if len(b) > 65536 || block == nil || block.Type != kind || len(rest) != 0 {
		return nil, fmt.Errorf("expected a single PEM %s", kind)
	}
	return block.Bytes, nil
}

func run(args []string, out io.Writer) error {
	if len(args) == 0 {
		return errors.New("expected init, enroll, rotate, revoke, or export")
	}
	action := args[0]
	f := flag.NewFlagSet("avari-membership "+action, flag.ContinueOnError)
	cluster := f.String("cluster", "", "cluster ID")
	node := f.String("node", "", "node ID")
	version := f.Uint64("version", 0, "next event version")
	db := f.String("db", "", "offline issuance SQLite file")
	root := f.String("authority", "", "Ed25519 PKCS#8 private PEM")
	cert := f.String("cert", "", "node TLS leaf PEM")
	result := f.String("result", "", "owner Ed25519 public key PEM")
	if err := f.Parse(args[1:]); err != nil {
		return err
	}
	if f.NArg() != 0 || *cluster == "" || *db == "" || *root == "" {
		return errors.New("expected cluster, db and authority")
	}
	switch action {
	case "enroll", "rotate", "revoke":
		if *node == "" || *version == 0 {
			return errors.New("expected node and version")
		}
	case "init", "export":
	default:
		return errors.New("unknown action")
	}
	der, err := read(*root, "PRIVATE KEY")
	if err != nil {
		return err
	}
	private, err := x509.ParsePKCS8PrivateKey(der)
	if err != nil {
		return err
	}
	key, ok := private.(ed25519.PrivateKey)
	if !ok {
		return errors.New("expected Ed25519 authority")
	}
	ctx := context.Background()
	pub := key.Public().(ed25519.PublicKey)
	if action == "init" {
		return trust.InitMembershipIssuer(*db, *cluster, pub)
	}
	reg, err := trust.OpenMembershipIssuer(*db, *cluster, pub)
	if err != nil {
		return err
	}
	defer reg.Close()
	if action == "export" {
		history, err := reg.MembershipHistory(ctx)
		if err != nil {
			return err
		}
		return json.NewEncoder(out).Encode(history)
	}
	var spki []byte
	var signing ed25519.PublicKey
	if action == "revoke" {
		if *cert != "" || *result != "" {
			return errors.New("revoke uses the registered keys")
		}
		spki, signing, err = reg.CurrentNodeKeys(ctx, *node)
		if err != nil {
			return err
		}
	} else {
		der, err := read(*cert, "CERTIFICATE")
		if err != nil {
			return err
		}
		leaf, err := x509.ParseCertificate(der)
		if err != nil {
			return err
		}
		if leaf.IsCA || time.Now().Before(leaf.NotBefore) || !time.Now().Before(leaf.NotAfter) {
			return errors.New("expected a current leaf certificate")
		}
		spki = leaf.RawSubjectPublicKeyInfo
		raw, err := read(*result, "PUBLIC KEY")
		if err != nil {
			return err
		}
		pub, err := x509.ParsePKIXPublicKey(raw)
		if err != nil {
			return err
		}
		signing, ok = pub.(ed25519.PublicKey)
		if !ok {
			return errors.New("expected Ed25519 result public key")
		}
	}
	const typ = "avari-node-event-v1"
	token, err := sign(key, typ, []any{typ, *cluster, *node, *version, action, spki, signing})
	if err != nil {
		return err
	}
	if err := reg.ApplyMembership(ctx, token); err != nil {
		return err
	}
	_, err = fmt.Fprintln(out, token)
	return err
}

func sign(key ed25519.PrivateKey, typ string, fields []any) (string, error) {
	payload, err := json.Marshal(fields)
	if err != nil {
		return "", err
	}
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.EdDSA, Key: key}, (&jose.SignerOptions{}).WithType(jose.ContentType(typ)))
	if err != nil {
		return "", err
	}
	signed, err := signer.Sign(payload)
	if err != nil {
		return "", err
	}
	token, err := signed.CompactSerialize()
	if err != nil {
		return "", err
	}
	return token, nil
}
