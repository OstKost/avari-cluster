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
	"strings"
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
		return errors.New("expected issue-catalog-grant, assign-catalog, init, enroll, rotate, revoke, export, export-trust, issue-grant, show-grant, revoke-grant, record-grant, checkpoint or sign-json")
	}
	return runAt(args, out, time.Now())
}
func runAt(args []string, out io.Writer, now time.Time) error {
	action := args[0]
	f := flag.NewFlagSet("avari-membership "+action, flag.ContinueOnError)
	cluster := f.String("cluster", "", "cluster ID")
	node := f.String("node", "", "node ID")
	version := f.Uint64("version", 0, "next event version")
	db := f.String("db", "", "offline issuance SQLite file")
	root := f.String("authority", "", "Ed25519 PKCS#8 private PEM")
	cert := f.String("cert", "", "node TLS leaf PEM")
	result := f.String("result", "", "owner Ed25519 public key PEM")
	challenge := f.String("challenge", "", "node challenge")
	ttl := f.Duration("ttl", 0, "checkpoint or grant validity")
	event := f.String("event", "", "signed grant event file")
	events := f.String("events", "", "JSON array file of signed grant events for sync-grants")
	recordType := f.String("record-type", "", "JWS type for sign-json")
	recordFile := f.String("record-file", "", "JSON payload file for sign-json")
	fenced := f.String("fenced-owner", "", "previous catalog owner confirmed fenced")
	reconciled := f.Bool("reconciled", false, "confirm catalog state reconciliation")
	var grant grantOptions
	f.StringVar(&grant.user, "user", "", "catalog user UUID for get, rename or delete")
	f.Int64Var(&grant.epoch, "catalog-epoch", 0, "current catalog epoch")
	f.StringVar(&grant.id, "grant", "", "grant ID")
	f.StringVar(&grant.role, "role", "", "authority-assigned role")
	f.StringVar(&grant.profile, "profile", "", "profile ID")
	f.StringVar(&grant.scope, "scope", "", "catalog list/get/create/rename/delete or profile create, critical:create, revoke, block, unblock, critical:rotate or critical:export")
	f.StringVar(&grant.subject, "subject", "", "subject Ed25519 public key PEM")
	f.StringVar(&grant.actor, "actor", "", "session actor account ID for issue-session-grant")
	if err := f.Parse(args[1:]); err != nil {
		return err
	}
	if f.NArg() != 0 || *cluster == "" || *root == "" || (*db == "" && action != "sign-json") {
		return errors.New("expected cluster, db and authority")
	}
	switch action {
	case "assign-catalog", "enroll", "rotate", "revoke":
		if *node == "" || *version == 0 {
			return errors.New("expected node and version")
		}
	case "init", "export", "export-trust", "issue-catalog-grant", "issue-grant", "issue-session-grant", "show-grant", "revoke-grant", "record-grant", "sync-grants", "checkpoint", "sign-json":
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
	if action == "sign-json" {
		if *recordType == "" || *recordFile == "" {
			return errors.New("expected record-type and record-file")
		}
		raw, err := os.ReadFile(*recordFile)
		if err != nil {
			return err
		}
		if len(raw) == 0 || len(raw) > 65536 || !json.Valid(raw) {
			return errors.New("invalid JSON record")
		}
		token, err := signRaw(key, *recordType, raw)
		if err != nil {
			return err
		}
		_, err = fmt.Fprintln(out, token)
		return err
	}
	if action == "init" {
		return trust.InitMembershipIssuer(*db, *cluster, pub)
	}
	reg, err := trust.OpenMembershipIssuer(*db, *cluster, pub)
	if err != nil {
		return err
	}
	defer reg.Close()
	switch action {
	case "assign-catalog":
		if *version > 1<<63-1 {
			return errors.New("invalid catalog epoch")
		}
		const typ = "avari-catalog-epoch-v1"
		token, err := sign(key, typ, []any{typ, *cluster, *node, *version})
		if err != nil {
			return err
		}
		if err := reg.RecordCatalogEpoch(ctx, token, *fenced, *reconciled); err != nil {
			return err
		}
		_, err = fmt.Fprintln(out, token)
		return err
	case "issue-session-grant":
		return grant.runSession(ctx, reg, key, *cluster, *node, *ttl, now, out)
	case "issue-catalog-grant", "issue-grant", "show-grant", "revoke-grant":
		return grant.run(ctx, reg, key, action, *cluster, *node, *ttl, now, out)
	case "export-trust":
		history, err := reg.TrustHistory(ctx)
		if err != nil {
			return err
		}
		return json.NewEncoder(out).Encode(history)
	case "export":
		history, err := reg.MembershipHistory(ctx)
		if err != nil {
			return err
		}
		return json.NewEncoder(out).Encode(history)
	case "record-grant":
		file, err := os.Open(*event)
		if err != nil {
			return err
		}
		defer file.Close()
		raw, err := io.ReadAll(io.LimitReader(file, 65538))
		if err != nil {
			return err
		}
		if len(raw) > 65537 {
			return trust.ErrUnauthorized
		}
		return reg.ApplyGrantEvent(ctx, strings.TrimSpace(string(raw)))
	case "sync-grants":
		if *events == "" {
			return errors.New("expected events file")
		}
		file, err := os.Open(*events)
		if err != nil {
			return err
		}
		defer file.Close()
		raw, err := io.ReadAll(io.LimitReader(file, 8<<20+1))
		if err != nil {
			return err
		}
		if len(raw) > 8<<20 {
			return errors.New("grant events file too large")
		}
		var list []string
		if err := json.Unmarshal(raw, &list); err != nil || len(list) > 10000 {
			return errors.New("invalid grant events file")
		}
		applied := 0
		for _, item := range list {
			trimmed := strings.TrimSpace(item)
			if trimmed == "" {
				return trust.ErrUnauthorized
			}
			if err := reg.ApplyGrantEvent(ctx, trimmed); err != nil {
				return err
			}
			applied++
		}
		return json.NewEncoder(out).Encode(map[string]int{"events": applied})
	case "checkpoint":
		data, err := reg.CheckpointPayload(ctx, *node, *challenge, now, *ttl)
		if err != nil {
			return err
		}
		token, err := sign(key, trust.CheckpointType, data)
		if err != nil {
			return err
		}
		_, err = fmt.Fprintln(out, token)
		return err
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
	return signRaw(key, typ, payload)
}

func signRaw(key ed25519.PrivateKey, typ string, payload []byte) (string, error) {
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
