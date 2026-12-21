// avari-cluster-updater checks a signed release manifest and applies accepted
// release bundles on the server side. It needs only outbound HTTPS access.
package main

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/OstKost/avari-cluster/backend/internal/updater"
)

var version = "dev"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	os.Exit(run(ctx, os.Args[1:], os.Stdout, os.Stderr))
}

func usage(w io.Writer) {
	fmt.Fprint(w, `usage:
  avari-cluster-updater check [--config FILE] [--version V]
  avari-cluster-updater apply [--config FILE] [--version V] [--force]
  avari-cluster-updater keygen --out-private FILE --out-public FILE
  avari-cluster-updater manifest --version V --channel C --artifact-dir DIR --base-url URL [--compat-file FILE] [--node-storage-schema N] [--out FILE]
  avari-cluster-updater sign-manifest --key-file FILE --in FILE --out FILE
  avari-cluster-updater verify-manifest --public-key-file FILE --in FILE --signature FILE
  avari-cluster-updater version
`)
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		usage(stderr)
		return 2
	}
	switch args[0] {
	case "check":
		return runUpdate(ctx, false, args[1:], stdout, stderr)
	case "apply":
		return runUpdate(ctx, true, args[1:], stdout, stderr)
	case "keygen":
		return runKeygen(args[1:], stdout, stderr)
	case "manifest":
		return runManifest(args[1:], stdout, stderr)
	case "sign-manifest":
		return runSignManifest(args[1:], stderr)
	case "verify-manifest":
		return runVerifyManifest(args[1:], stdout, stderr)
	case "version":
		fmt.Fprintln(stdout, version)
		return 0
	case "help", "-h", "--help":
		usage(stdout)
		return 0
	default:
		fmt.Fprintf(stderr, "unknown command %q\n", args[0])
		usage(stderr)
		return 2
	}
}

func runUpdate(ctx context.Context, apply bool, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("update", flag.ContinueOnError)
	fs.SetOutput(stderr)
	configPath := fs.String("config", "/etc/avari-cluster-updater/config.json", "path to updater config")
	requested := fs.String("version", "", "require this release version in the manifest")
	force := fs.Bool("force", false, "allow reinstalling the current version when the pair is accepted")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 0 {
		fmt.Fprintf(stderr, "unexpected arguments: %s\n", strings.Join(fs.Args(), " "))
		return 2
	}
	cfg, err := updater.LoadConfig(*configPath)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	engine, err := updater.NewEngine(cfg)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	engine.Stdout = stdout
	engine.Stderr = stderr
	res, err := engine.Run(ctx, apply, *requested, *force)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	switch res.Status {
	case "applied":
		fmt.Fprintf(stdout, "applied from=%s to=%s\n", res.Current, res.Available)
	case "update-available":
		fmt.Fprintf(stdout, "update available current=%s available=%s\n", res.Current, res.Available)
	case "up-to-date":
		fmt.Fprintf(stdout, "up-to-date current=%s available=%s\n", res.Current, res.Available)
	default:
		fmt.Fprintf(stdout, "status=%s current=%s available=%s\n", res.Status, res.Current, res.Available)
	}
	return 0
}

func runKeygen(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("keygen", flag.ContinueOnError)
	fs.SetOutput(stderr)
	outPrivate := fs.String("out-private", "", "new private key file (0600)")
	outPublic := fs.String("out-public", "", "new public key file")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 0 || *outPrivate == "" || *outPublic == "" {
		fmt.Fprintln(stderr, "keygen requires --out-private and --out-public")
		return 2
	}
	priv, pub, err := updater.GenerateKeyPairPEM()
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	if err := writeNewFile(*outPrivate, priv, 0600); err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	if err := writeNewFile(*outPublic, pub, 0644); err != nil {
		_ = os.Remove(*outPrivate)
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "generated private key: %s\ngenerated public key: %s\n", *outPrivate, *outPublic)
	return 0
}

func writeNewFile(path string, data []byte, perm os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		os.Remove(path)
		return err
	}
	if err := f.Close(); err != nil {
		os.Remove(path)
		return err
	}
	return nil
}

func runManifest(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("manifest", flag.ContinueOnError)
	fs.SetOutput(stderr)
	ver := fs.String("version", "", "release version")
	channel := fs.String("channel", "stable", "release channel")
	artifactDir := fs.String("artifact-dir", "", "directory with versioned bundle archives")
	baseURL := fs.String("base-url", "", "base URL where archives are published")
	compatFile := fs.String("compat-file", "packaging/release/compat.json", "compatibility matrix")
	nodeSchema := fs.Int("node-storage-schema", 0, "Node storage schema (defaults to compat matrix)")
	out := fs.String("out", "", "output manifest path (defaults to stdout)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 0 || *ver == "" || *artifactDir == "" || *baseURL == "" {
		fmt.Fprintln(stderr, "manifest requires --version, --artifact-dir and --base-url")
		return 2
	}
	compat, err := updater.LoadCompat(*compatFile)
	if err != nil {
		fmt.Fprintf(stderr, "error: load compat matrix: %v\n", err)
		return 1
	}
	if *nodeSchema == 0 {
		*nodeSchema = compat.NodeStorageSchema
	}
	_, data, err := updater.BuildManifest(*ver, *channel, *baseURL, *artifactDir, compat, *nodeSchema, time.Now())
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	if *out == "" {
		if _, err := stdout.Write(data); err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return 1
		}
		return 0
	}
	if err := updater.WriteFileAtomic(*out, data, 0644); err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	var m updater.Manifest
	_ = json.Unmarshal(data, &m)
	fmt.Fprintf(stderr, "wrote manifest release=%s channel=%s artifacts=%d\n", m.Release, m.Channel, len(m.Artifacts))
	return 0
}

func runSignManifest(args []string, stderr io.Writer) int {
	fs := flag.NewFlagSet("sign-manifest", flag.ContinueOnError)
	fs.SetOutput(stderr)
	keyFile := fs.String("key-file", "", "Ed25519 PKCS#8 private key file")
	in := fs.String("in", "", "manifest file")
	out := fs.String("out", "", "signature file")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 0 || *keyFile == "" || *in == "" || *out == "" {
		fmt.Fprintln(stderr, "sign-manifest requires --key-file, --in and --out")
		return 2
	}
	priv, err := updater.ReadPrivateKeyFile(*keyFile)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	manifest, err := os.ReadFile(*in)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	if len(manifest) == 0 || len(manifest) > 1<<20 {
		fmt.Fprintln(stderr, "error: manifest size is out of range")
		return 1
	}
	if _, err := updater.ParseManifest(manifest); err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	sig := updater.SignManifest(priv, manifest)
	pub, ok := priv.Public().(ed25519.PublicKey)
	if !ok || updater.VerifyManifest(pub, manifest, sig) != nil {
		fmt.Fprintln(stderr, "error: generated signature failed verification")
		return 1
	}
	if err := updater.WriteFileAtomic(*out, sig, 0644); err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	return 0
}

func runVerifyManifest(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("verify-manifest", flag.ContinueOnError)
	fs.SetOutput(stderr)
	pubFile := fs.String("public-key-file", "", "Ed25519 public key file")
	in := fs.String("in", "", "manifest file")
	sigFile := fs.String("signature", "", "signature file")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 0 || *pubFile == "" || *in == "" || *sigFile == "" {
		fmt.Fprintln(stderr, "verify-manifest requires --public-key-file, --in and --signature")
		return 2
	}
	pub, err := updater.ReadPublicKeyFile(*pubFile)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	manifest, err := os.ReadFile(*in)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	sig, err := os.ReadFile(*sigFile)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	if err := updater.VerifyManifest(pub, manifest, sig); err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	if _, err := updater.ParseManifest(manifest); err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	fmt.Fprintln(stdout, "manifest signature OK")
	return 0
}
