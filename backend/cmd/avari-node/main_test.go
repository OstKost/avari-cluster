package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/OstKost/avari-cluster/backend/internal/lab/fakegate"
	"github.com/OstKost/avari-cluster/backend/internal/node/profiles"
	"github.com/OstKost/avari-cluster/backend/internal/node/runtime"
	"github.com/OstKost/avari-cluster/backend/internal/node/storage"
	"github.com/OstKost/avari-cluster/backend/internal/node/trust"
	"github.com/OstKost/avari-cluster/backend/internal/ownerclient"
	"github.com/OstKost/avari-cluster/backend/internal/runtimeport"
	"github.com/go-jose/go-jose/v4"
)

type scenario int

const (
	normal scenario = iota
	partitioned
	distributed
	catchup
	remoteRevoke
	blocking
	rotation
	exportConfig
	awgVM
	hy2VM
	mieruVM
	serviceVM
	deleteFirst
	patchFirst
	runtimeCollision
)

func TestRuntimeCollision(t *testing.T)  { runCluster(t, runtimeCollision) }
func TestDeleteBeforePatch(t *testing.T) { runCluster(t, deleteFirst) }
func TestPatchBeforeDelete(t *testing.T) { runCluster(t, patchFirst) }

func TestSystemdOwnerVM(t *testing.T) {
	if os.Getenv("AVARI_DISPOSABLE_VM") != "yes" {
		t.Skip("requires disposable systemd VM")
	}
	runCluster(t, serviceVM)
}

func TestHy2OwnerVM(t *testing.T) {
	if os.Getenv("AVARI_DISPOSABLE_VM") != "yes" {
		t.Skip("requires disposable Hy2 VM")
	}
	runCluster(t, hy2VM)
}

func TestAWGOwnerVM(t *testing.T) {
	if os.Getenv("AVARI_DISPOSABLE_VM") != "yes" {
		t.Skip("requires isolated AWG VM")
	}
	runCluster(t, awgVM)
}

func TestOwnerConfigExport(t *testing.T) { runCluster(t, exportConfig) }

func TestProfileRotation(t *testing.T) { runCluster(t, rotation) }

func TestProfileBlocking(t *testing.T) { runCluster(t, blocking) }

func TestRemoteRevokeAfterSnapshot(t *testing.T) { runCluster(t, remoteRevoke) }

func TestSnapshotCatchup(t *testing.T) { runCluster(t, catchup) }
func TestNodeProcesses(t *testing.T)   { runCluster(t, normal) }
func TestHybridPartition(t *testing.T) { runCluster(t, partitioned) }
func runCluster(t *testing.T, scenario scenario) {
	partition := scenario == partitioned
	check := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	dir, e := os.MkdirTemp("/tmp", "avari-node-")
	check(e)
	t.Cleanup(func() { os.RemoveAll(dir) })
	write := func(name string, b []byte) string {
		p := filepath.Join(dir, name)
		check(os.WriteFile(p, b, 0600))
		return p
	}
	marshal := func(v any) []byte { b, e := json.Marshal(v); check(e); return b }
	key := func() ed25519.PrivateKey { _, k, e := ed25519.GenerateKey(rand.Reader); check(e); return k }
	saveKey := func(name string, k ed25519.PrivateKey) string {
		der, e := x509.MarshalPKCS8PrivateKey(k)
		check(e)
		return write(name, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))
	}
	sign := func(k ed25519.PrivateKey, typ string, fields ...any) string {
		signer, e := jose.NewSigner(jose.SigningKey{Algorithm: jose.EdDSA, Key: k}, (&jose.SignerOptions{}).WithType(jose.ContentType(typ)))
		check(e)
		s, e := signer.Sign(marshal(append([]any{typ, "lab"}, fields...)))
		check(e)
		v, e := s.CompactSerialize()
		check(e)
		return v
	}
	binary := filepath.Join(dir, "avari-node")
	if scenario == awgVM || scenario == hy2VM || scenario == mieruVM || scenario == serviceVM {
		binary = filepath.Join(os.Getenv("AVARI_VM_BIN"), filepath.Base(binary))
	} else if out, e := exec.Command("go", "build", "-o", binary, ".").CombinedOutput(); e != nil {
		t.Fatalf("%v %s", e, out)
	}
	now := time.Now()
	caKey, root, user := key(), key(), key()
	ca := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "lab"}, IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign, NotBefore: now.Add(-time.Hour), NotAfter: now.Add(time.Hour)}
	issue := func(n int64, k ed25519.PrivateKey) string {
		tpl := &x509.Certificate{SerialNumber: big.NewInt(n), Subject: pkix.Name{CommonName: "local"}, DNSNames: []string{"localhost"}, KeyUsage: x509.KeyUsageDigitalSignature, NotBefore: ca.NotBefore, NotAfter: ca.NotAfter}
		if n == 1 {
			tpl = ca
		}
		der, e := x509.CreateCertificate(rand.Reader, tpl, ca, k.Public(), caKey)
		check(e)
		return write(tpl.SerialNumber.String()+".crt", pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
	}
	caPath := issue(1, caKey)
	opKey := key()
	opPath := issue(2, opKey)
	op, e := tls.LoadX509KeyPair(opPath, saveKey("operator.key", opKey))
	check(e)
	pool := x509.NewCertPool()
	b, e := os.ReadFile(caPath)
	check(e)
	pool.AppendCertsFromPEM(b)
	client := &http.Client{Timeout: time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool, ServerName: "localhost", Certificates: []tls.Certificate{op}}}}
	defer client.CloseIdleConnections()
	var reservations []net.Listener
	address := func() string {
		l, e := net.Listen("tcp", "127.0.0.1:0")
		check(e)
		reservations = append(reservations, l)
		return l.Addr().String()
	}
	tool := filepath.Join(dir, "avari-membership")
	if scenario == awgVM || scenario == hy2VM || scenario == mieruVM || scenario == serviceVM {
		tool = filepath.Join(os.Getenv("AVARI_VM_BIN"), filepath.Base(tool))
	} else if out, e := exec.Command("go", "build", "-o", tool, "../avari-membership").CombinedOutput(); e != nil {
		t.Fatalf("%v %s", e, out)
	}
	authority := saveKey("authority.pem", root)
	invoke := func(action string, extra ...string) string {
		t.Helper()
		args := []string{action, "-db", filepath.Join(dir, "offline.db"), "-cluster", "lab", "-authority", authority}
		out, e := exec.Command(tool, append(args, extra...)...).CombinedOutput()
		if e != nil {
			t.Fatalf("%s: %v %s", action, e, out)
		}
		return strings.TrimSpace(string(out))
	}
	register := func(action, version string, c config, result ed25519.PrivateKey) string {
		der, e := x509.MarshalPKIXPublicKey(result.Public())
		check(e)
		pub := write(c.Node+version+".pub", pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der}))
		return invoke(action, "-node", c.Node, "-version", version, "-cert", c.Certificate, "-result", pub)
	}
	var members []string
	ids := []string{"a", "b"}
	if scenario == distributed || scenario == catchup || scenario == remoteRevoke {
		ids = append(ids, "c")
	}
	nodes := make([]config, len(ids))
	gates := make([]*fakegate.Gate, len(ids))
	servers := make([]*http.Server, len(ids))
	lost := &heldReply{committed: make(chan struct{})}
	for i, id := range ids {
		tlsKey, result := key(), key()
		c := config{TrustMaxAge: "1m", Cluster: "lab", Node: id, Root: root.Public().(ed25519.PublicKey), DataDir: filepath.Join(dir, id), HTTPS: address(), GRPC: address(), Socket: filepath.Join(dir, id+".sock"), PeerCA: caPath, OperatorCA: caPath, OperatorCert: opPath, Certificate: issue(int64(i+3), tlsKey), TLSKey: saveKey(id+".key", tlsKey), SigningKey: saveKey(id+".sign", result)}
		members = append(members, register("enroll", "1", c, result))
		nodes[i] = c
		if scenario == serviceVM {
			continue
		}
		if (scenario == awgVM || scenario == hy2VM || scenario == mieruVM) && id == "b" {
			nodes[i].Socket = os.Getenv("AVARI_VM_SOCKET")
			continue
		}
		gate, e := fakegate.Open(filepath.Join(dir, id+".db"))
		check(e)
		gates[i] = gate
		t.Cleanup(func() { gate.Close() })
		l, e := net.Listen("unix", c.Socket)
		check(e)
		var port runtime.Gate = gate
		if (scenario == distributed || scenario == rotation) && id == "b" {
			if scenario == rotation {
				lost.target = "first"
			}
			lost.Gate = gate
			port = lost
		}
		srv := runtimeport.NewServer(port, func(*net.UnixConn) bool { return true })
		servers[i] = srv
		go srv.Serve(l)
		t.Cleanup(func() { srv.Close() })
	}
	for _, l := range reservations {
		check(l.Close())
	}
	subjectDER, e := x509.MarshalPKIXPublicKey(user.Public())
	check(e)
	subjectPath := write("actor.pub", pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: subjectDER}))
	type issued struct {
		Grant, Event string
		Revoked      bool
	}
	issueGrant := func(id, profile, role, scope string) issued {
		var output issued
		data := invoke("issue-grant", "-grant", id, "-node", "b", "-profile", profile, "-role", role, "-scope", scope, "-subject", subjectPath, "-ttl", "10m")
		check(json.Unmarshal([]byte(data), &output))
		if output.Grant == "" || output.Event == "" || output.Revoked || data != invoke("show-grant", "-grant", id) {
			t.Fatal("issuance recovery failed")
		}
		return output
	}
	regular := issueGrant("g", "p", "web-admin", "create")
	limited := issueGrant("limited", "protected", "desktop-admin", "critical:create")
	grant, critical := regular.Grant, limited.Grant
	nodes[0].Grants = []string{regular.Event, limited.Event}
	for _, event := range nodes[0].Grants {
		invoke("record-grant", "-event", write("event.jws", []byte(event)))
	}
	criticalSig := sign(user, "avari-command-v1", "limited", "critical-op", "protected", "b", "awg", 0, "create")
	criticalBody := marshal(map[string]any{"operation_id": "critical-op", "profile_id": "protected", "owner_id": "b", "protocol": "awg", "envelope": marshal([]string{critical, criticalSig})})
	signature := sign(user, "avari-command-v1", "g", "op", "p", "b", "awg", 0, "create")
	body := marshal(map[string]any{"operation_id": "op", "profile_id": "p", "owner_id": "b", "protocol": "awg", "envelope": marshal([]string{grant, signature})})
	request := func(i int, path string, status int, want string) {
		t.Helper()
		var got string
		for deadline := time.Now().Add(12 * time.Second); time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
			url := "https://" + nodes[i].HTTPS + path
			var res *http.Response
			var err error
			if path == "/api/v1/profiles" {
				res, err = client.Post(url, "application/json", bytes.NewReader(body))
			} else {
				res, err = client.Get(url)
			}
			if err != nil {
				got = err.Error()
				continue
			}
			data, err := io.ReadAll(res.Body)
			res.Body.Close()
			check(err)
			got = res.Status + " " + string(data)
			if res.StatusCode == status && strings.Contains(string(data), want) {
				return
			}
		}
		t.Fatalf("node %d %s expected %d %s got %s", i, path, status, want, got)
	}
	var links [2]*relay
	if partition {
		for i := range links {
			links[i] = newRelay(t, nodes[1-i].GRPC)
		}
	}
	var sensitive [][]byte
	assertClean := func(raw []byte) {
		t.Helper()
		for _, secret := range sensitive {
			if bytes.Contains(raw, secret) {
				t.Fatal("synthetic configuration disclosed outside export")
			}
		}
	}
	var crashOwner func()
	launch := func(i int) func(bool) {
		c, p := nodes[i], nodes[1]
		if i == 1 {
			p = nodes[0]
		}
		if partition {
			p.GRPC = links[i].Addr().String()
		}
		c.Membership = members
		c.Peers = []struct{ ID, Address, ServerName string }{{p.Node, p.GRPC, "localhost"}}
		if scenario == distributed && i == 1 {
			c.Peers = append(c.Peers, struct{ ID, Address, ServerName string }{"c", nodes[2].GRPC, "localhost"})
		}
		cmd := exec.Command(binary, "-config", write(c.Node+".json", marshal(c)))
		var log bytes.Buffer
		cmd.Stderr = &log
		cmd.Stdout = &log
		check(cmd.Start())
		finished := make(chan error, 1)
		go func() { finished <- cmd.Wait() }()
		stopped := false
		stop := func(signal bool) {
			if stopped {
				return
			}
			stopped = true
			if signal {
				cmd.Process.Signal(syscall.SIGTERM)
			}
			select {
			case e := <-finished:
				assertClean(log.Bytes())
				if e != nil {
					t.Errorf("%v %s", e, log.String())
				}
			case <-time.After(8 * time.Second):
				cmd.Process.Kill()
				<-finished
				t.Errorf("shutdown timeout %s", log.String())
			}
		}
		if i == 1 {
			crashOwner = func() {
				check(cmd.Process.Kill())
				stopped = true
				select {
				case err := <-finished:
					exit, ok := err.(*exec.ExitError)
					if !ok || exit.Sys().(syscall.WaitStatus).Signal() != syscall.SIGKILL {
						t.Fatalf("expected killed owner, got %v", err)
					}
				case <-time.After(5 * time.Second):
					t.Fatal("owner did not exit")
				}
			}
		}
		t.Cleanup(func() { stop(true) })
		request(i, "/live", 204, "")
		request(i, "/ready", 204, "")
		request(i, "/ready/runtime", 204, "")
		return stop
	}
	proofTTL := "1m"
	proof := func(i int) string {
		res, e := client.Get("https://" + nodes[i].HTTPS + "/admin/v1/trust/challenge")
		check(e)
		data, e := io.ReadAll(res.Body)
		res.Body.Close()
		check(e)
		if res.StatusCode != 200 {
			t.Fatalf("challenge %d", res.StatusCode)
		}
		return invoke("checkpoint", "-node", nodes[i].Node, "-challenge", strings.TrimSpace(string(data)), "-ttl", proofTTL)
	}
	post := func(i int, path, typ string, body []byte, want int) {
		t.Helper()
		res, e := client.Post("https://"+nodes[i].HTTPS+path, typ, bytes.NewReader(body))
		check(e)
		res.Body.Close()
		if res.StatusCode != want {
			t.Fatalf("post %s got %d want %d", path, res.StatusCode, want)
		}
	}
	const checkpoint = "/admin/v1/trust/checkpoint"
	const criticalStatus = "/api/v1/operations/critical-op"
	if scenario == runtimeCollision {
		nodes[1].Grants = nodes[0].Grants
		check(gates[1].Ensure(t.Context(), "op", profiles.Profile{ID: "unrelated", OwnerID: "b", Protocol: "awg", Version: 1}))
		launch(0)
		stop := launch(1)
		post(0, "/api/v1/profiles", "application/json", body, 202)
		for _, i := range []int{0, 1} {
			request(i, "/api/v1/operations/op", 200, "Failed")
			request(i, "/admin/v1/confirmed/b/p", 404, "")
		}
		stop(true)
		launch(1)
		post(1, "/api/v1/profiles", "application/json", body, 202)
		request(1, "/api/v1/operations/op", 200, "Failed")
		return
	}
	if scenario == serviceVM {
		exchange := os.Getenv("AVARI_VM_EXCHANGE")
		if !filepath.IsAbs(exchange) {
			t.Fatal("missing exchange")
		}
		emit := func(name string, b []byte) { check(os.WriteFile(filepath.Join(exchange, name), b, 0600)) }
		copyFile := func(path string) string {
			data, e := os.ReadFile(path)
			check(e)
			emit(filepath.Base(path), data)
			return filepath.Join("/etc/avari-node", filepath.Base(path))
		}
		other := issueGrant("second", "q", "web-admin", "create")
		revoke := issueGrant("remove", "p", "web-admin", "revoke")
		ep := issueGrant("ep", "p", "desktop-admin", "critical:export")
		eq := issueGrant("eq", "q", "desktop-admin", "critical:export")
		c := nodes[1]
		c.Membership = members
		c.Grants = []string{regular.Event, limited.Event, other.Event, revoke.Event, ep.Event, eq.Event}
		c.DataDir = "/var/lib/avari-node"
		c.Socket = "/run/avari-runtime/runtime.sock"
		c.Certificate = copyFile(c.Certificate)
		c.SigningKey = copyFile(c.SigningKey)
		c.TLSKey = copyFile(c.TLSKey)
		c.PeerCA = copyFile(c.PeerCA)
		c.OperatorCA = c.PeerCA
		c.OperatorCert = copyFile(c.OperatorCert)
		copyFile(filepath.Join(dir, "operator.key"))
		emit("port", []byte(strings.TrimPrefix(c.HTTPS, "127.0.0.1:")))
		emit("node.json", marshal(c))
		emit("prepared", nil)
		request(1, "/ready/runtime", 204, "")
		post(1, checkpoint, "application/jose", []byte(proof(1)), 204)
		post(1, "/api/v1/profiles", "application/json", body, 202)
		request(1, "/api/v1/operations/op", 200, "Applied")
		sig := sign(user, "avari-command-v1", "second", "other", "q", "b", "awg", 0, "create")
		post(1, "/api/v1/profiles", "application/json", marshal(map[string]any{"operation_id": "other", "profile_id": "q", "owner_id": "b", "protocol": "awg", "envelope": marshal([]string{other.Grant, sig})}), 202)
		request(1, "/api/v1/operations/other", 200, "Applied")
		registry, e := trust.OpenRegistry(filepath.Join(dir, "client.db"), "lab", root.Public().(ed25519.PublicKey))
		check(e)
		defer registry.Close()
		for _, event := range members {
			check(registry.ApplyMembership(t.Context(), event))
		}
		direct := ownerclient.Client{Cluster: "lab", Owner: "b", Address: c.HTTPS, ServerName: "localhost", Registry: registry, Roots: pool, Identity: op}
		for _, item := range []struct {
			id string
			g  issued
		}{{"p", ep}, {"q", eq}} {
			data, e := direct.Export(t.Context(), item.id, "e"+item.id, item.g.Grant, user)
			check(e)
			emit(item.id+".conf", data)
		}
		sig = sign(user, "avari-command-v1", "remove", "removed", "p", "b", "", 1, "revoke")
		removal := marshal(map[string]any{"operation_id": "removed", "owner_id": "b", "expected_version": 1, "envelope": marshal([]string{revoke.Grant, sig})})
		emit("remove.json", removal)
		return
	}
	if scenario == awgVM || scenario == hy2VM || scenario == mieruVM {
		protocol, probe := "hy2", probeHy2
		if scenario == mieruVM {
			protocol, probe = "mieru", probeMieru
		}
		if scenario != awgVM {
			sig := sign(user, "avari-command-v1", "g", "op", "p", "b", protocol, 0, "create")
			body = marshal(map[string]any{"operation_id": "op", "profile_id": "p", "owner_id": "b", "protocol": protocol, "envelope": marshal([]string{grant, sig})})
		}
		export := issueGrant("export", "p", "desktop-admin", "critical:export")
		rotate := issueGrant("rotate", "p", "desktop-admin", "critical:rotate")
		revoke := issueGrant("revoke", "p", "desktop-admin", "revoke")
		nodes[0].Grants = append(nodes[0].Grants, export.Event, rotate.Event, revoke.Event)
		nodes[1].Grants = nodes[0].Grants
		launch(0)
		launch(1)
		for _, i := range []int{0, 1} {
			post(i, checkpoint, "application/jose", []byte(proof(i)), 204)
		}
		registry, err := trust.OpenRegistry(filepath.Join(dir, "client.db"), "lab", root.Public().(ed25519.PublicKey))
		check(err)
		defer registry.Close()
		for _, event := range members {
			check(registry.ApplyMembership(t.Context(), event))
		}
		direct := ownerclient.Client{Cluster: "lab", Owner: "b", Address: nodes[1].HTTPS, ServerName: "localhost", Registry: registry, Roots: pool, Identity: op}
		fetch := func() []byte {
			data, err := direct.Export(t.Context(), "p", "export", export.Grant, user)
			check(err)
			if scenario == awgVM && !bytes.HasPrefix(data, []byte("[Interface]")) {
				t.Fatal("expected AWG config")
			}
			return data
		}
		exchange := os.Getenv("AVARI_VM_EXCHANGE")
		publish := func(name string, data []byte) {
			if scenario != awgVM {
				token := probe(t, data, true)
				sensitive = append(sensitive, []byte(token), []byte(base64.StdEncoding.EncodeToString(data)))
				return
			}
			keyLine := bytes.SplitN(data, []byte("\n"), 3)
			if len(keyLine) != 3 || !bytes.HasPrefix(keyLine[1], []byte("PrivateKey = ")) {
				t.Fatal("missing AWG key")
			}
			encoded := bytes.TrimPrefix(keyLine[1], []byte("PrivateKey = "))
			secret, err := base64.StdEncoding.DecodeString(string(encoded))
			if err != nil || len(secret) != 32 {
				t.Fatal("invalid AWG key")
			}
			sensitive = append(sensitive, secret, encoded, []byte(base64.StdEncoding.EncodeToString(data)))
			path := filepath.Join(exchange, name)
			check(os.WriteFile(path+".tmp", data, 0600))
			check(os.Rename(path+".tmp", path))
			for end := time.Now().Add(25 * time.Second); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
				if _, err := os.Stat(path + ".ok"); err == nil {
					return
				}
			}
			t.Fatalf("no response for %s", name)
		}
		post(0, "/api/v1/profiles", "application/json", body, 202)
		request(0, "/api/v1/operations/op", 200, "Applied")
		original := fetch()
		publish("initial.conf", original)
		change := func(kind string, version int, g issued) {
			sig := sign(user, "avari-command-v1", kind, kind, "p", "b", "", version, kind)
			data := marshal(map[string]any{"operation_id": kind, "owner_id": "b", "expected_version": version, "envelope": marshal([]string{g.Grant, sig})})
			path := "https://" + nodes[0].HTTPS + "/api/v1/profiles/p"
			method := "DELETE"
			if kind == "rotate" {
				method = "POST"
				path += "/rotate"
			}
			req, err := http.NewRequest(method, path, bytes.NewReader(data))
			check(err)
			req.Header.Set("Content-Type", "application/json")
			res, err := client.Do(req)
			check(err)
			res.Body.Close()
			if res.StatusCode != 202 {
				t.Fatal(res.StatusCode)
			}
			request(0, "/api/v1/operations/"+kind, 200, "Applied")
		}
		change("rotate", 1, rotate)
		updated := fetch()
		if bytes.Equal(original, updated) {
			t.Fatal("unchanged export")
		}
		change("rotate", 1, rotate)
		if !bytes.Equal(updated, fetch()) {
			t.Fatal("duplicate rotation")
		}
		publish("updated.conf", updated)
		if scenario != awgVM {
			probe(t, original, false)
		}
		change("revoke", 2, revoke)
		if scenario != awgVM {
			probe(t, updated, false)
		}
		if _, err = direct.Export(t.Context(), "p", "export", export.Grant, user); !errors.Is(err, ownerclient.ErrDenied) {
			t.Fatal("expected denied export")
		}
		for _, node := range nodes {
			files, e := filepath.Glob(filepath.Join(node.DataDir, "*.db*"))
			check(e)
			if len(files) == 0 {
				t.Fatal("missing node database")
			}
			for _, file := range files {
				raw, e := os.ReadFile(file)
				check(e)
				assertClean(raw)
			}
		}

		return
	}
	if scenario == exportConfig {
		g := issueGrant("export", "p", "desktop-admin", "critical:export")
		block := issueGrant("block", "p", "web-admin", "block")
		nodes[0].Grants = append(nodes[0].Grants, g.Event, block.Event)
		nodes[1].Grants = nodes[0].Grants
		launch(0)
		launch(1)
		post(1, "/api/v1/profiles", "application/json", body, 202)
		request(1, "/api/v1/operations/op", 200, "Applied")
		request(0, "/admin/v1/confirmed/b/p", 200, `"Version":1`)
		const path = "/api/v1/profiles/p/config"
		call := func(node int, nonce, auth string, want int) []byte {
			t.Helper()
			method, url := "GET", "https://"+nodes[node].HTTPS+path
			if nonce == "" {
				method = "POST"
				url += "/challenge"
			}
			req, e := http.NewRequest(method, url, nil)
			check(e)
			req.Header.Set("X-Avari-Owner", "b")
			if nonce != "" {
				req.Header.Set("X-Avari-Challenge", nonce)
				req.Header.Set("Authorization", "Avari "+auth)
			}
			res, e := client.Do(req)
			check(e)
			defer res.Body.Close()
			data, e := io.ReadAll(res.Body)
			check(e)
			if res.StatusCode != want || res.Header.Get("Cache-Control") != "no-store" || res.Header.Get("Location") != "" || want != 200 && len(data) != 0 {
				t.Fatalf("export got %d want %d", res.StatusCode, want)
			}
			return data
		}
		challenge := func() (string, string) {
			var c struct {
				Nonce   string
				Version uint64
			}
			check(json.Unmarshal(call(1, "", "", 200), &c))
			if c.Nonce == "" || c.Version != 1 {
				t.Fatal("invalid challenge")
			}
			sig := sign(user, "avari-command-v1", "export", c.Nonce, "p", "b", "", c.Version, "export")
			return c.Nonce, base64.RawURLEncoding.EncodeToString(marshal([]string{g.Grant, sig}))
		}
		call(0, "", "", 421)
		nonce, auth := challenge()
		call(1, nonce, auth, 403)
		post(1, checkpoint, "application/jose", []byte(proof(1)), 204)
		nonce, _ = challenge()
		call(1, nonce, base64.RawURLEncoding.EncodeToString(marshal([]string{regular.Grant, signature})), 403)
		nonce, auth = challenge()
		data := call(1, nonce, auth, 200)
		var config struct {
			Format string
			Token  []byte
		}
		if json.Unmarshal(data, &config) != nil || config.Format != "avari-lab-v1" || len(config.Token) != 32 {
			t.Fatal("invalid lab configuration")
		}
		sensitive = [][]byte{config.Token, []byte(base64.StdEncoding.EncodeToString(config.Token)), []byte(base64.StdEncoding.EncodeToString(data))}
		registry, e := trust.OpenRegistry(filepath.Join(dir, "client.db"), "lab", root.Public().(ed25519.PublicKey))
		check(e)
		defer registry.Close()
		for _, event := range members {
			check(registry.ApplyMembership(t.Context(), event))
		}
		direct := ownerclient.Client{Cluster: "lab", Owner: "b", Address: nodes[0].HTTPS, ServerName: "localhost", Registry: registry, Roots: pool, Identity: op}
		if _, e := direct.Export(t.Context(), "p", "export", g.Grant, user); !errors.Is(e, ownerclient.ErrWrongOwner) {
			t.Fatalf("wrong owner: %v", e)
		}
		direct.Address = nodes[1].HTTPS
		got, e := direct.Export(t.Context(), "p", "export", g.Grant, user)
		check(e)
		if !bytes.Equal(data, got) {
			t.Fatal("owner client returned different configuration")
		}
		call(1, nonce, auth, 403)
		nonce, auth = challenge()
		unavailableNonce, unavailableAuth := challenge()
		// Simulate an unavailable runtime by temporarily removing the Unix
		// socket path. Existing connections are closed before the request.
		socket := nodes[1].Socket
		check(os.Rename(socket, socket+".offline"))
		servers[1].SetKeepAlivesEnabled(false)
		call(1, unavailableNonce, unavailableAuth, 503)
		check(os.Rename(socket+".offline", socket))
		servers[1].SetKeepAlivesEnabled(true)
		sig := sign(user, "avari-command-v1", "block", "lock", "p", "b", "", 1, "block")
		patch := marshal(map[string]any{"operation_id": "lock", "owner_id": "b", "expected_version": 1, "action": "block", "envelope": marshal([]string{block.Grant, sig})})
		req, e := http.NewRequest("PATCH", "https://"+nodes[1].HTTPS+"/api/v1/profiles/p", bytes.NewReader(patch))
		check(e)
		req.Header.Set("Content-Type", "application/json")
		res, e := client.Do(req)
		check(e)
		res.Body.Close()
		request(1, "/api/v1/operations/lock", 200, "Applied")
		call(1, nonce, auth, 503)
		call(1, "", "", 403)
		for _, node := range nodes {
			files, e := filepath.Glob(filepath.Join(node.DataDir, "*.db*"))
			check(e)
			if len(files) == 0 {
				t.Fatal("missing node database")
			}
			for _, file := range files {
				raw, e := os.ReadFile(file)
				check(e)
				assertClean(raw)
			}
		}
		return
	}
	if scenario == rotation {
		g := issueGrant("rotate", "p", "desktop-admin", "critical:rotate")
		nodes[0].Grants = append(nodes[0].Grants, g.Event)
		nodes[1].Grants = nodes[0].Grants
		launch(0)
		launch(1)
		post(1, "/api/v1/profiles", "application/json", body, 202)
		request(1, "/api/v1/operations/op", 200, "Applied")
		const path = "/admin/v1/confirmed/b/p"
		request(0, path, 200, `"Version":1`)
		rotate := func(node int, id string, version int, want int) {
			t.Helper()
			sig := sign(user, "avari-command-v1", "rotate", id, "p", "b", "", version, "rotate")
			data := marshal(map[string]any{"operation_id": id, "owner_id": "b", "expected_version": version, "envelope": marshal([]string{g.Grant, sig})})
			post(node, "/api/v1/profiles/p/rotate", "application/json", data, want)
		}
		rotate(0, "first", 1, 403)
		for _, i := range []int{0, 1} {
			post(i, checkpoint, "application/jose", []byte(proof(i)), 204)
		}
		rotate(0, "first", 1, 202)
		select {
		case <-lost.committed:
		case <-time.After(15 * time.Second):
			t.Fatal("rotation did not commit")
		}
		request(1, "/api/v1/operations/first", 200, "Applying")
		crashOwner()
		launch(1)
		post(1, checkpoint, "application/jose", []byte(proof(1)), 204)
		rotate(1, "first", 1, 202)
		request(1, "/api/v1/operations/first", 200, "Applied")
		request(0, "/api/v1/operations/first", 200, "Applied")
		request(0, path, 200, `"RotatedAt":2`)
		if got := lost.calls.Load(); got != 1 {
			t.Fatalf("rotation issued %d times", got)
		}
		rotate(0, "stale", 1, 202)
		request(0, "/api/v1/operations/stale", 200, "Conflict")
		rotate(0, "next", 2, 202)
		request(0, "/api/v1/operations/next", 200, "Applied")
		rotate(0, "first", 1, 202)
		for _, i := range []int{0, 1} {
			request(i, path, 200, `"RotatedAt":3`)
			request(i, path, 200, `"Version":3`)
		}
		return
	}
	if scenario == blocking || scenario == deleteFirst || scenario == patchFirst {
		block := issueGrant("block", "p", "web-admin", "block")
		unblock := issueGrant("unblock", "p", "web-admin", "unblock")
		remove := issueGrant("revoke", "p", "web-admin", "revoke")
		nodes[0].Grants = []string{regular.Event, block.Event, unblock.Event, remove.Event}
		nodes[1].Grants = nodes[0].Grants
		stopOwner := launch(1)
		post(1, "/api/v1/profiles", "application/json", body, 202)
		request(1, "/api/v1/operations/op", 200, "Applied")
		launch(0)
		const path = "/admin/v1/confirmed/b/p"
		request(0, path, 200, `"Version":1`)
		mutate := func(id, action string, version int, g issued, want int) {
			t.Helper()
			sig := sign(user, "avari-command-v1", action, id, "p", "b", "", version, action)
			fields := map[string]any{"operation_id": id, "owner_id": "b", "expected_version": version, "action": action, "envelope": marshal([]string{g.Grant, sig})}
			method := "PATCH"
			if action == "revoke" {
				method = "DELETE"
				delete(fields, "action")
			}
			data := marshal(fields)
			req, e := http.NewRequest(method, "https://"+nodes[0].HTTPS+"/api/v1/profiles/p", bytes.NewReader(data))
			check(e)
			req.Header.Set("Content-Type", "application/json")
			res, e := client.Do(req)
			check(e)
			res.Body.Close()
			if res.StatusCode != want {
				t.Fatalf("%s got %d want %d", id, res.StatusCode, want)
			}
		}
		if scenario != blocking {
			stopOwner(true)
			if scenario == deleteFirst {
				mutate("delete", "revoke", 1, remove, 202)
				mutate("lock", "block", 1, block, 202)
			} else {
				mutate("lock", "block", 1, block, 202)
				mutate("delete", "revoke", 1, remove, 202)
			}
			for _, id := range []string{"lock", "delete"} {
				request(0, "/api/v1/operations/"+id, 200, "AcceptedLocally")
			}
			stopOwner = launch(1)
			lockStatus, deleteStatus := "Conflict", "Applied"
			if scenario == patchFirst {
				lockStatus, deleteStatus = deleteStatus, lockStatus
			}
			for _, i := range []int{0, 1} {
				request(i, "/api/v1/operations/lock", 200, lockStatus)
				request(i, "/api/v1/operations/delete", 200, deleteStatus)
			}
			version := 2
			if scenario == patchFirst {
				request(0, path, 200, `"Blocked":true`)
				mutate("retry-delete", "revoke", 2, remove, 202)
				request(0, "/api/v1/operations/retry-delete", 200, "Applied")
				version = 3
			}
			request(0, path, 200, `"Revoked":true`)
			stopOwner(true)
			launch(1)
			mutate("lock", "block", 1, block, 202)
			request(0, "/api/v1/operations/lock", 200, lockStatus)
			mutate("resurrect", "unblock", version, unblock, 202)
			request(0, "/api/v1/operations/resurrect", 200, "Conflict")
			for _, i := range []int{0, 1} {
				request(i, path, 200, `"Revoked":true`)
				request(i, path, 200, fmt.Sprintf(`"Version":%d`, version))
			}
			actual, e := gates[1].Observe(context.Background(), "p")
			check(e)
			if actual == nil || !actual.Revoked || actual.Blocked || actual.Version != uint64(version) {
				t.Fatal(actual)
			}
			return
		}
		mutate("lock", "block", 1, block, 202)
		request(0, "/api/v1/operations/lock", 200, "Applied")
		request(0, path, 200, `"Blocked":true`)
		observed, e := gates[1].Observe(context.Background(), "p")
		check(e)
		if observed == nil || !observed.Blocked || observed.Version != 2 {
			t.Fatal(observed)
		}
		mutate("wrong", "unblock", 2, block, 403)
		mutate("stale", "unblock", 1, unblock, 202)
		request(0, "/api/v1/operations/stale", 200, "Conflict")
		request(0, path, 200, `"Blocked":true`)
		mutate("unlock", "unblock", 2, unblock, 202)
		request(0, "/api/v1/operations/unlock", 200, "Applied")
		request(0, path, 200, `"Version":3`)
		mutate("lock", "block", 1, block, 202)
		request(0, "/api/v1/operations/lock", 200, "Applied")
		observed, e = gates[1].Observe(context.Background(), "p")
		check(e)
		if observed == nil || observed.Blocked || observed.Revoked || observed.Version != 3 {
			t.Fatal(observed)
		}
		return
	}
	if scenario == catchup || scenario == remoteRevoke {
		revoke := issueGrant("remove", "p", "web-admin", "revoke")
		nodes[1].Grants = []string{regular.Event, revoke.Event}
		nodes[0].Grants = nodes[1].Grants
		stopOwner := launch(1)
		post(1, "/api/v1/profiles", "application/json", body, 202)
		request(1, "/api/v1/operations/op", 200, "Applied")
		const path = "/admin/v1/confirmed/b/p"
		stop := launch(0)
		request(0, path, 200, `"Revoked":false`)
		sender := 1
		if scenario == remoteRevoke {
			sender = 0
		} else {
			stop(true)
		}
		submitRevoke := func(id string) {
			sig := sign(user, "avari-command-v1", "remove", id, "p", "b", "", 1, "revoke")
			data := marshal(map[string]any{"operation_id": id, "owner_id": "b", "expected_version": 1, "envelope": marshal([]string{revoke.Grant, sig})})
			req, e := http.NewRequest("DELETE", "https://"+nodes[sender].HTTPS+"/api/v1/profiles/p", bytes.NewReader(data))
			check(e)
			req.Header.Set("Content-Type", "application/json")
			res, e := client.Do(req)
			check(e)
			res.Body.Close()
			if res.StatusCode != 202 {
				t.Fatal(res.StatusCode)
			}
		}
		if scenario == remoteRevoke {
			stopOwner(true)
			submitRevoke("remove-op")
			submitRevoke("stale-op")
			request(0, "/api/v1/operations/stale-op", 200, "AcceptedLocally")
			stopOwner = launch(1)
		} else {
			submitRevoke("remove-op")
		}
		request(1, "/api/v1/operations/remove-op", 200, "Applied")
		if scenario == remoteRevoke {
			request(0, "/api/v1/operations/remove-op", 200, "Applied")
			for _, i := range []int{0, 1} {
				request(i, "/api/v1/operations/stale-op", 200, "Conflict")
			}
			stopOwner(true)
			launch(1)
			post(1, "/api/v1/profiles", "application/json", body, 202)
			request(1, "/api/v1/operations/op", 200, "Applied")
			request(1, path, 200, `"Revoked":true`)
			current, e := gates[1].Observe(context.Background(), "p")
			check(e)
			if current == nil || !current.Revoked || current.Version != 2 {
				t.Fatalf("runtime after replay: %+v", current)
			}
			stop(true)
		}
		for _, i := range []int{0, 2} {
			stop := launch(i)
			request(i, path, 200, `"Revoked":true`)
			request(i, path, 200, `"Version":2`)
			request(i, "/api/v1/operations/op", 404, "")
			stop(true)
			db, e := storage.Open(filepath.Join(nodes[i].DataDir, "operations.db"))
			check(e)
			defer db.Close()
			jobs, e := db.PendingRuntimeJobs(context.Background(), 0, 10)
			check(e)
			profile, e := gates[i].Observe(context.Background(), "p")
			check(e)
			if len(jobs) != 0 || profile != nil {
				t.Fatal("replication changed local runtime")
			}
		}
		return
	}
	if scenario == distributed {
		const status = "/api/v1/operations/op"
		const api = "/api/v1/profiles"
		nodes[2].Grants = nodes[0].Grants
		stopA := launch(0)
		stopC := launch(2)
		post(0, api, "application/json", body, 202)
		request(0, status, 200, "AcceptedLocally")
		stopA(true)
		stopA = launch(0)
		request(0, status, 200, "AcceptedLocally")
		launch(1)
		select {
		case <-lost.committed:
		case <-time.After(15 * time.Second):
			t.Fatal("runtime mutation not committed")
		}
		request(1, status, 200, "Applying")
		crashOwner()
		post(2, api, "application/json", body, 202)
		request(2, status, 200, "AcceptedLocally")
		stopB := launch(1)
		for i := range nodes {
			request(i, status, 200, "Applied")
		}
		request(1, "/admin/v1/audit/op", 200, `"stage":"recovery"`)
		post(2, api, "application/json", body, 202)
		stopC(true)
		stopA(true)
		stopB(true)
		if got := lost.calls.Load(); got != 1 {
			t.Fatalf("Ensure called %d times", got)
		}
		want := profiles.Profile{ID: "p", OwnerID: "b", Protocol: "awg", Version: 1}
		for i, c := range nodes {
			db, e := storage.Open(filepath.Join(c.DataDir, "operations.db"))
			check(e)
			defer db.Close()
			saved, envelope, e := db.SignedCommand(context.Background(), "op")
			check(e)
			if saved.OperationID != "op" || saved.ProfileID != "p" || saved.OwnerID != "b" || saved.Kind != profiles.Create || !bytes.Equal(envelope, marshal([]string{grant, signature})) {
				t.Fatalf("node %d different command", i)
			}
			actual, e := db.Profile(context.Background(), "p")
			check(e)
			if actual != want {
				t.Fatalf("node %d profile %+v", i, actual)
			}
			events, e := db.Audit(context.Background(), "op", 0, 10)
			check(e)
			if len(events) != 3 || events[0].Stage != "admission" || events[2].Outcome != "Applied" || events[0].Actor != fmt.Sprintf("%x", sha256.Sum256(user.Public().(ed25519.PublicKey))) || events[2].Actor != events[0].Actor {
				t.Fatalf("node %d audit %+v", i, events)
			}
			if i == 1 && (events[1].Stage != "decision" || events[2].Stage != "recovery") {
				t.Fatalf("unexpected owner events %+v", events)
			}
			if i != 1 && (events[1].Stage != "import-decision" || events[2].Stage != "import-runtime") {
				t.Fatalf("unexpected replica events %+v", events)
			}
			pending, e := db.ListPending(context.Background(), "b", 0, 10)
			check(e)
			waiting, e := db.ListAwaitingResults(context.Background(), "b", 0, 10)
			check(e)
			if len(pending)+len(waiting) > 0 {
				t.Fatalf("node %d still has pending work", i)
			}
			runtimeProfile, e := gates[i].Observe(context.Background(), "p")
			check(e)
			if i == 1 && (runtimeProfile == nil || *runtimeProfile != want) || i != 1 && runtimeProfile != nil {
				t.Fatalf("node %d runtime mismatch", i)
			}
		}
		return
	}
	if partition {
		const adm = "/admin/v1/grants"
		const api = "/api/v1/profiles"
		const joseType = "application/jose"
		const jsonType = "application/json"
		makeCreate := func(id string, scope string) (issued, []byte) {
			g := issueGrant(id, id, "desktop-admin", scope)
			sig := sign(user, "avari-command-v1", id, id, id, "b", "awg", 0, "create")
			return g, marshal(map[string]any{"operation_id": id, "profile_id": id, "owner_id": "b", "protocol": "awg", "envelope": marshal([]string{g.Grant, sig})})
		}
		delayed, queued := makeCreate("delayed", "create")
		next, valid := makeCreate("next", "create")
		expired, blocked := makeCreate("expired", "critical:create")
		nodes[0].Grants = append(nodes[0].Grants, delayed.Event, next.Event, expired.Event)
		nodes[1].Grants = nodes[0].Grants
		launch(0)
		launch(1)
		post(1, checkpoint, joseType, []byte(proof(1)), 204)
		post(0, checkpoint, joseType, []byte(proof(0)), 204)
		post(0, api, jsonType, criticalBody, 202)
		request(0, criticalStatus, 200, "Applied")
		// Both directions have exchanged signed data. Give B a shorter lease.
		proofTTL = "4s"
		post(1, checkpoint, joseType, []byte(proof(1)), 204)
		request(1, "/ready/trust", 204, "")
		for _, link := range links {
			if link.cut(true) < 2 {
				t.Fatal("missing established peer connection")
			}
		}
		request(1, "/ready/trust", 503, "")
		for i := range nodes {
			request(i, "/ready", 204, "")
			request(i, "/ready/runtime", 204, "")
		}
		post(1, api, jsonType, blocked, 403)
		request(1, "/api/v1/operations/expired", 404, "")
		forgedSig := sign(key(), "avari-command-v1", "g", "forged", "p", "b", "awg", 0, "create")
		forged := marshal(map[string]any{"operation_id": "forged", "profile_id": "p", "owner_id": "b", "protocol": "awg", "envelope": marshal([]string{grant, forgedSig})})
		post(1, api, jsonType, forged, 403)
		request(1, "/api/v1/operations/forged", 404, "")
		post(1, api, jsonType, body, 202)
		request(1, "/api/v1/operations/op", 200, "Applied")
		post(1, api, jsonType, body, 202)
		res, e := client.Get("https://" + nodes[1].HTTPS + "/admin/v1/audit/op")
		check(e)
		var audit []struct{ Stage, Outcome string }
		e = json.NewDecoder(res.Body).Decode(&audit)
		res.Body.Close()
		check(e)
		if res.StatusCode != 200 || len(audit) != 3 || audit[0].Stage != "admission" || audit[1].Stage != "decision" || audit[2].Stage != "runtime" || audit[2].Outcome != "Applied" {
			t.Fatalf("unexpected replay history: %+v", audit)
		}
		post(0, api, jsonType, queued, 202)
		post(0, api, jsonType, valid, 202)
		// Place the revocation beyond one full replication page.
		for i := range 16 {
			id := fmt.Sprintf("extra-%d", i)
			g := sign(root, "avari-grant-v2", id, user.Public(), "b", id, "create", now.Unix()-10, now.Unix()+600, "web-admin")
			event := sign(root, "avari-grant-event-v1", id, 1, "issue", g)
			invoke("record-grant", "-event", write("extra.jws", []byte(event)))
			post(0, adm, joseType, []byte(event), 204)
		}
		var rev issued
		check(json.Unmarshal([]byte(invoke("revoke-grant", "-grant", "delayed")), &rev))
		post(0, adm, joseType, []byte(rev.Event), 204)
		post(0, api, jsonType, queued, 403)
		request(0, "/api/v1/operations/delayed", 200, "AcceptedLocally")
		request(1, "/api/v1/operations/delayed", 404, "")
		request(1, "/api/v1/operations/next", 404, "")
		assertProfile := func(id string, present bool) {
			t.Helper()
			p, e := gates[1].Observe(context.Background(), id)
			check(e)
			if (p != nil) != present || p != nil && (p.Version != 1 || p.Revoked) {
				t.Fatalf("profile %s unexpected %+v", id, p)
			}
		}
		assertProfile("protected", true)
		assertProfile("p", true)
		assertProfile("expired", false)
		for _, link := range links {
			link.cut(false)
		}
		request(0, "/api/v1/operations/next", 200, "Applied")
		request(0, "/api/v1/operations/delayed", 200, "Rejected")
		request(1, "/admin/v1/audit/delayed", 200, `"outcome":"Denied"`)
		request(1, "/api/v1/operations/delayed", 200, "Rejected")
		assertProfile("delayed", false)
		assertProfile("next", true)
		proofTTL = "1m"
		post(1, checkpoint, joseType, []byte(proof(1)), 204)
		post(1, api, jsonType, blocked, 202)
		request(1, "/api/v1/operations/expired", 200, "Applied")
		assertProfile("expired", true)
		assertProfile("protected", true)
		post(1, api, jsonType, queued, 403)
		return
	}
	stopA := launch(0)
	request(0, "/ready/trust", 503, "")
	post(0, "/api/v1/profiles", "application/json", criticalBody, 403)
	request(0, criticalStatus, 404, "")
	firstProof := proof(0)
	post(0, checkpoint, "application/jose", []byte(firstProof), 204)
	request(0, "/ready/trust", 204, "")
	post(0, "/api/v1/profiles", "application/json", criticalBody, 202)
	other, e := tls.LoadX509KeyPair(nodes[1].Certificate, nodes[1].TLSKey)
	check(e)
	unauthorized := &http.Client{Timeout: time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool, ServerName: "localhost", Certificates: []tls.Certificate{other}}}}
	defer unauthorized.CloseIdleConnections()
	res, e := unauthorized.Get("https://" + nodes[0].HTTPS + "/metrics")
	check(e)
	res.Body.Close()
	if res.StatusCode != 403 {
		t.Fatalf("unapproved metrics client: %d", res.StatusCode)
	}
	request(0, "/metrics", 200, "avari_coordination_failed_cycles_total")
	request(0, "/api/v1/profiles", 202, "")
	const status = "/api/v1/operations/op"
	request(0, status, 200, "AcceptedLocally")
	// A connection with no TLS handshake must not exhaust the shutdown budget.
	idle, e := net.DialTimeout("tcp", nodes[0].HTTPS, time.Second)
	check(e)
	request(0, "/live", 204, "")
	stopA(true)
	idle.Close()
	launch(0)
	request(0, status, 200, "AcceptedLocally")
	post(0, checkpoint, "application/jose", []byte(firstProof), 403)
	request(0, "/ready/trust", 503, "")
	stopB := launch(1)
	request(1, status, 200, "Applied")
	request(0, status, 200, "Applied")
	request(1, "/ready/trust", 503, "")
	request(0, criticalStatus, 200, "AcceptedLocally")
	if p, e := gates[1].Observe(context.Background(), "protected"); e != nil || p != nil {
		t.Fatalf("critical before confirmation %v %v", p, e)
	}
	post(1, checkpoint, "application/jose", []byte(proof(1)), 204)
	request(1, criticalStatus, 200, "Applied")
	request(0, criticalStatus, 200, "Applied")
	var revoked issued
	revocation := invoke("revoke-grant", "-grant", "g")
	check(json.Unmarshal([]byte(revocation), &revoked))
	if !revoked.Revoked || revoked.Grant != grant || revocation != invoke("show-grant", "-grant", "g") || revocation != invoke("revoke-grant", "-grant", "g") {
		t.Fatal("inconsistent grant revocation")
	}
	post(0, "/admin/v1/grants", "application/jose", []byte(revoked.Event), 204)
	post(0, "/api/v1/profiles", "application/json", body, 403)
	request(1, "/ready/trust", 503, "")
	post(1, "/api/v1/profiles", "application/json", body, 403)
	request(1, status, 200, "Applied")
	const audit = "/admin/v1/audit/op"
	request(0, audit, 200, `"stage":"import-runtime"`)
	request(1, audit, 200, `"stage":"runtime"`)
	for i := range nodes {
		request(i, audit, 200, fmt.Sprintf("%x", sha256.Sum256(user.Public().(ed25519.PublicKey))))
		request(i, audit, 200, `"outcome":"Denied"`)
		request(i, audit+"?after=-1", 400, "")
	}
	res, e = unauthorized.Get("https://" + nodes[0].HTTPS + audit)
	check(e)
	res.Body.Close()
	if res.StatusCode != 403 {
		t.Fatalf("unapproved audit reader: %d", res.StatusCode)
	}
	stopB(true)
	stopB = launch(1)
	request(1, audit, 200, `"stage":"decision"`)
	request(1, status, 200, "Applied")
	apply := func(i int, event string, want int) {
		t.Helper()
		res, e := client.Post("https://"+nodes[i].HTTPS+"/admin/v1/membership", "application/jose", strings.NewReader(event))
		check(e)
		res.Body.Close()
		if res.StatusCode != want {
			t.Fatalf("membership on %d: %d want %d", i, res.StatusCode, want)
		}
	}
	apply(0, "invalid", 403)
	nextTLS, nextSigning := key(), key()
	nodes[1].Certificate = issue(5, nextTLS)
	nodes[1].TLSKey = saveKey("next.key", nextTLS)
	nodes[1].SigningKey = saveKey("next.sign", nextSigning)
	rotation := register("rotate", "2", nodes[1], nextSigning)
	apply(1, rotation, 204)
	stopB(false)
	apply(0, rotation, 204)
	check(json.Unmarshal([]byte(invoke("export")), &members))
	if len(members) != 3 || members[2] != rotation {
		t.Fatal("missing rotation in export")
	}
	stopB = launch(1)
	request(1, status, 200, "Applied")
	revoke := invoke("revoke", "-node", "b", "-version", "3")
	apply(1, revoke, 204)
	stopB(false)
	apply(0, revoke, 204)
	apply(0, rotation, 204)
	check(servers[0].Close())
	request(0, "/ready/runtime", 503, "")
	request(0, "/ready", 204, "")
	request(0, status, 200, "Applied")
	for i, g := range gates {
		p, e := g.Observe(context.Background(), "p")
		check(e)
		if i == 0 && p != nil || i == 1 && (p == nil || p.Version != 1 || p.Revoked) {
			t.Fatalf("gate %d: %+v", i, p)
		}
	}
}

func TestDataDirectoryExclusiveToNode(t *testing.T) {
	dir := t.TempDir()
	first, e := lockNode(dir, "a")
	if e != nil {
		t.Fatal(e)
	}
	if second, e := lockNode(dir, "a"); e == nil {
		second.Close()
		t.Fatal("concurrent writer accepted")
	}
	if e := first.Close(); e != nil {
		t.Fatal(e)
	}
	if other, e := lockNode(dir, "b"); e == nil {
		other.Close()
		t.Fatal("directory reassigned")
	}
}
