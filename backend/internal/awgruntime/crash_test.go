package awgruntime

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/OstKost/avari-cluster/backend/internal/node/profiles"
)

type fileDeviceState struct {
	Peers  map[string]string `json:"peers"`
	Writes int               `json:"writes"`
}

type fileDevice struct {
	path string
}

func (d fileDevice) read() (fileDeviceState, error) {
	var state fileDeviceState
	raw, err := os.ReadFile(d.path)
	if errors.Is(err, os.ErrNotExist) {
		return fileDeviceState{Peers: map[string]string{}}, nil
	}
	if err != nil {
		return state, err
	}
	if err := json.Unmarshal(raw, &state); err != nil {
		return state, err
	}
	if state.Peers == nil {
		state.Peers = map[string]string{}
	}
	return state, nil
}

func (d fileDevice) write(state fileDeviceState) error {
	raw, err := json.Marshal(state)
	if err != nil {
		return err
	}
	tmp := d.path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	if _, err = f.Write(raw); err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(tmp, d.path)
}

func (d fileDevice) Peers(context.Context) (map[string]string, error) {
	state, err := d.read()
	return state.Peers, err
}

func (d fileDevice) Set(_ context.Context, key, addr string) error {
	state, err := d.read()
	if err != nil {
		return err
	}
	state.Writes++
	if addr == "" {
		delete(state.Peers, key)
	} else {
		state.Peers[key] = addr
	}
	return d.write(state)
}

type blockingDevice struct {
	fileDevice
	marker string
}

func (d blockingDevice) Set(ctx context.Context, key, addr string) error {
	if err := d.fileDevice.Set(ctx, key, addr); err != nil {
		return err
	}
	if err := os.WriteFile(d.marker, []byte("mutated\n"), 0600); err != nil {
		return err
	}
	select {}
}

func crashConfig() Config {
	return Config{
		Owner:        "b",
		ServerPublic: base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32)),
		Endpoint:     netip.MustParseAddrPort("192.0.2.1:51820"),
		Pool:         netip.MustParsePrefix("10.77.0.0/24"),
	}
}

func crashProfile() profiles.Profile {
	return profiles.Profile{ID: "a", OwnerID: "b", Protocol: "awg", Version: 1}
}

func TestAWGKillAfterDeviceMutationBeforeReply(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "runtime.db")
	keyPath := filepath.Join(dir, "vault.key")
	peersPath := filepath.Join(dir, "device.json")
	marker := filepath.Join(dir, "mutated")
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keyPath, key, 0600); err != nil {
		t.Fatal(err)
	}

	cmd := exec.Command(os.Args[0], "-test.run=^TestAWGDeviceKillHelper$")
	cmd.Env = append(os.Environ(),
		"AVARI_AWG_KILL_HELPER=1",
		"AVARI_AWG_KILL_DIR="+dir,
	)
	var output bytes.Buffer
	cmd.Stdout = &output
	cmd.Stderr = &output
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		if _, err := os.Stat(marker); err == nil {
			break
		}
		if time.Now().After(deadline) {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
			t.Fatalf("helper did not mutate device: %s", output.String())
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := cmd.Process.Signal(syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Wait(); err == nil {
		t.Fatal("helper exited instead of being killed")
	}

	device := fileDevice{path: peersPath}
	state, err := device.read()
	if err != nil {
		t.Fatal(err)
	}
	if state.Writes != 1 || len(state.Peers) != 1 {
		t.Fatalf("device after kill = %+v", state)
	}

	gate, err := Open(dbPath, key, crashConfig(), device)
	if err != nil {
		t.Fatal(err)
	}
	defer gate.Close()
	ctx := t.Context()
	if err := gate.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	observed, err := gate.Observe(ctx, "a")
	if err != nil || observed == nil || *observed != crashProfile() {
		t.Fatalf("observe after kill = %v, %v", observed, err)
	}
	if err := gate.Ensure(ctx, "first", crashProfile()); err != nil {
		t.Fatal(err)
	}
	conf, err := gate.Export(ctx, crashProfile())
	if err != nil || !bytes.Contains(conf, []byte("[Interface]")) {
		t.Fatalf("export after kill: %v", err)
	}
	state, err = device.read()
	if err != nil {
		t.Fatal(err)
	}
	if state.Writes != 1 {
		t.Fatalf("device mutation duplicated after kill: %+v", state)
	}
}

func TestAWGDeviceKillHelper(t *testing.T) {
	if os.Getenv("AVARI_AWG_KILL_HELPER") != "1" {
		t.Skip("helper for TestAWGKillAfterDeviceMutationBeforeReply")
	}
	dir := os.Getenv("AVARI_AWG_KILL_DIR")
	key, err := os.ReadFile(filepath.Join(dir, "vault.key"))
	if err != nil {
		t.Fatal(err)
	}
	device := blockingDevice{
		fileDevice: fileDevice{path: filepath.Join(dir, "device.json")},
		marker:     filepath.Join(dir, "mutated"),
	}
	gate, err := Open(filepath.Join(dir, "runtime.db"), key, crashConfig(), device)
	if err != nil {
		t.Fatal(err)
	}
	if err := gate.Ensure(context.Background(), "first", crashProfile()); err != nil {
		t.Fatal(err)
	}
	t.Fatal("Ensure returned instead of being blocked after device mutation")
}
