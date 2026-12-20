package awgruntime

import (
	"bytes"
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func cliFixture(t *testing.T, serverPublic, outputPublic, allowedPath string, failAllowed bool) CLI {
	t.Helper()
	dir := t.TempDir()
	script := "#!/bin/sh\nset -eu\ncase \"$*\" in\n" +
		"  'show avtest public-key') printf '%s\\n' '" + outputPublic + "' ;;\n"
	if failAllowed {
		script += "  'show avtest allowed-ips') exit 17 ;;\n"
	} else {
		script += "  'show avtest allowed-ips') cat '" + allowedPath + "' ;;\n"
	}
	script += "  *) exit 20 ;;\nesac\n"
	path := filepath.Join(dir, "awg")
	if err := os.WriteFile(path, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	return CLI{Binary: path, Interface: "avtest", ServerPublic: strings.TrimSpace(serverPublic)}
}

func TestCLIObservesValidAndRejectsUncertainPeers(t *testing.T) {
	key := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32))
	valid := cliFixture(t, key, key, filepath.Join("testdata", "awg-direct-v1", "allowed-ips.txt"), false)
	peers, err := valid.Peers(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"c7LYt2qptTZgAyvI9di+46OuTjs6f9Sa3oH3NHo0qmg=": "10.77.0.2/32",
		"f0QvtOzJ3WzeRjWIH74rtDO2ewBJNcQzDSHjb2gaDhI=": "10.77.0.3/32",
	}
	if !reflect.DeepEqual(peers, want) {
		t.Fatalf("peers = %#v", peers)
	}

	legacy := cliFixture(t, key, key, filepath.Join("testdata", "awg-direct-v1", "legacy-allowed-ips.txt"), false)
	if _, err := legacy.Peers(t.Context()); !errors.Is(err, ErrDevice) {
		t.Fatalf("legacy observation accepted: %v", err)
	}

	wrongServer := cliFixture(t, base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{8}, 32)), key,
		filepath.Join("testdata", "awg-direct-v1", "allowed-ips.txt"), false)
	if _, err := wrongServer.Peers(t.Context()); !errors.Is(err, ErrDevice) {
		t.Fatalf("wrong server key accepted: %v", err)
	}

	failing := cliFixture(t, key, key, "", true)
	peers, err = failing.Peers(t.Context())
	if !errors.Is(err, ErrDevice) || peers != nil {
		t.Fatalf("observation failure became %#v, %v", peers, err)
	}
}
