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
	"github.com/OstKost/avari-cluster/backend/internal/node/catalog"
	"github.com/OstKost/avari-cluster/backend/internal/node/profiles"
	"github.com/OstKost/avari-cluster/backend/internal/node/runtime"
	"github.com/OstKost/avari-cluster/backend/internal/node/storage"
	"github.com/OstKost/avari-cluster/backend/internal/node/trust"
	"github.com/OstKost/avari-cluster/backend/internal/ownerclient"
	"github.com/OstKost/avari-cluster/backend/internal/runtimeport"
	"github.com/go-jose/go-jose/v4"
	"sync/atomic"
)

func TestDistributedReplay(t *testing.T) {
	vm := os.Getenv("AVARI_AWG_VM")
	protocol := "awg"
	if vm != "" && os.Getenv("AVARI_COMBINED") == "yes" {
		protocol = "hy2"
	} else if vm != "" && os.Getenv("AVARI_COMBINED") == "mieru" {
		protocol = "mieru"
	} else if vm != "" && os.Getenv("AVARI_COMBINED") == "vless" {
		protocol = "vless"
	}
	if vm != "" && (os.Getuid() != 65534 || !strings.HasPrefix(vm, "/run/avari-test.")) {
		t.Fatal("requires disposable guest")
	}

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
	if vm != "" {
		binary = filepath.Join("/usr/local/libexec/avari-lab", filepath.Base(binary))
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
	if vm != "" {
		tool = filepath.Join("/usr/local/libexec/avari-lab", filepath.Base(tool))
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
	invoke("init")
	var members []string
	ids := []string{"a", "b", "c"}
	nodes := make([]config, len(ids))
	gates := make([]runtime.Gate, len(ids))
	token := []byte(rand.Text())
	lost := &heldReply{committed: make(chan struct{}), rotated: make(chan struct{})}
	for i, id := range ids {
		tlsKey, result := key(), key()
		c := config{TrustMaxAge: "1m", Cluster: "lab", Node: id, Root: root.Public().(ed25519.PublicKey), DataDir: filepath.Join(dir, id), HTTPS: address(), GRPC: address(), Socket: filepath.Join(dir, id+".sock"), PeerCA: caPath, OperatorCA: caPath, OperatorCert: opPath, Certificate: issue(int64(i+3), tlsKey), TLSKey: saveKey(id+".key", tlsKey), SigningKey: saveKey(id+".sign", result)}
		members = append(members, register("enroll", "1", c, result))
		nodes[i] = c
		gate, e := fakegate.Open(filepath.Join(dir, id+".db"))
		check(e)
		gates[i] = gate
		t.Cleanup(func() { gate.Close() })
		l, e := net.Listen("unix", c.Socket)
		check(e)
		var port runtime.Gate = gate
		if id == "b" {
			if vm != "" {
				gates[i] = runtimeport.NewClient(filepath.Join(vm, "runtime.sock"))
			}
			lost.Gate = gates[i]
			port = lost
		}
		var adapter runtime.Gate = labPort{port}
		if id == "b" {
			if vm != "" {
				adapter = vmPort{labPort{port}, gates[i].(*runtimeport.Client)}
			} else {
				adapter = exportPort{labPort{port}, token, gate}
			}
		}
		srv := runtimeport.NewServer(adapter, func(*net.UnixConn) bool { return true })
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
	grant := regular.Grant
	g := issueGrant("export", "p", "desktop-admin", "critical:export")
	rotation := issueGrant("rotate", "p", "desktop-admin", "critical:rotate")
	removal := issueGrant("remove", "p", "web-admin", "revoke")
	nodes[0].Grants = []string{regular.Event, g.Event, rotation.Event, removal.Event}
	for _, event := range nodes[0].Grants {
		invoke("record-grant", "-event", write("event.jws", []byte(event)))
	}
	signature := sign(user, "avari-command-v1", "g", "op", "p", "b", protocol, 0, "create")
	body := marshal(map[string]any{"operation_id": "op", "profile_id": "p", "owner_id": "b", "protocol": protocol, "envelope": marshal([]string{grant, signature})})
	encodedToken := []byte(base64.StdEncoding.EncodeToString(token))
	rotateSig := sign(user, "avari-command-v1", "rotate", "rot", "p", "b", "", 1, "rotate")
	rotate := marshal(map[string]any{"operation_id": "rot", "owner_id": "b", "expected_version": 1, "envelope": marshal([]string{rotation.Grant, rotateSig})})
	removeSig := sign(user, "avari-command-v1", "remove", "del", "p", "b", "", 2, "revoke")
	remove := marshal(map[string]any{"operation_id": "del", "owner_id": "b", "expected_version": 2, "envelope": marshal([]string{removal.Grant, removeSig})})
	sensitive := [][]byte{[]byte(removal.Grant), []byte(removeSig), []byte(rotation.Grant), []byte(rotateSig), encodedToken, []byte(grant), []byte(signature), token, []byte(g.Grant)}
	assertClean := func(raw []byte) {
		t.Helper()
		for _, secret := range sensitive {
			if bytes.Contains(raw, secret) {
				t.Fatal("signed grant or command leaked into logs or response")
			}
		}
	}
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
			assertClean(data)
			got = res.Status
			if res.StatusCode == status && strings.Contains(string(data), want) {
				return
			}
		}
		t.Fatalf("node %d %s expected %d %s got %s", i, path, status, want, got)
	}
	var crashOwner func()
	launch := func(i int) func(bool) {
		c, p := nodes[i], nodes[1]
		if i == 1 {
			p = nodes[0]
		}
		c.Membership = members
		c.Peers = []struct{ ID, Address, ServerName string }{{p.Node, p.GRPC, "localhost"}}
		if i == 1 {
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
					assertClean(log.Bytes())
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
		request(i, "/healthz", 204, "")
		request(i, "/ready", 204, "")
		request(i, "/ready/runtime", 204, "")
		return stop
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
	const status = "/api/v1/operations/op"
	const api = "/api/v1/profiles"
	nodes[2].Grants = nodes[0].Grants
	stopA := launch(0)
	stopC := launch(2)
	const catalogPath = "/admin/v1/catalog/epoch"
	initial := []byte(invoke("assign-catalog", "-node", "a", "-version", "1"))
	request(0, catalogPath, 503, "")
	post(0, catalogPath, "application/jose", []byte("bad"), 403)
	post(0, catalogPath, "application/jose", initial, 204)
	request(0, catalogPath, 200, `"owner_id":"a"`)
	post(0, api, "application/json", body, 202)
	request(0, status, 200, "AcceptedLocally")
	stopA(true)
	stopA = launch(0)
	request(0, catalogPath, 200, `"epoch":1`)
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
	registry, e := trust.OpenRegistry(filepath.Join(dir, "client.db"), "lab", root.Public().(ed25519.PublicKey))
	check(e)
	defer registry.Close()
	for _, event := range members {
		check(registry.ApplyMembership(t.Context(), event))
	}
	direct := ownerclient.Client{Cluster: "lab", Owner: "b", Address: nodes[0].HTTPS, ServerName: "localhost", Registry: registry, Roots: pool, Identity: op}
	generation := 0
	var credential []byte
	var session net.Conn
	var control []byte
	var secrets [][]byte
	dial := dialMieru
	if protocol == "vless" {
		dial = dialVLESS
	}
	if protocol == "mieru" || protocol == "vless" {
		adapter := runtimeport.NewClient(filepath.Join(vm, "runtime.sock"))
		other := profiles.Profile{ID: "control", OwnerID: "b", Protocol: protocol, Version: 1}
		check(adapter.Ensure(t.Context(), "control", other))
		control, e = adapter.Export(t.Context(), other)
		check(e)
		checkProxySession(t, dial(t, control, other.ID, true), true)
	}
	export := func(want error) {
		t.Helper()
		data, err := direct.Export(t.Context(), "p", "export", g.Grant, user)
		if !errors.Is(err, want) || want != nil && len(data) != 0 || want == nil && vm == "" && !bytes.Equal(data, token) {
			t.Fatalf("export error %v, want %v, size %d", err, want, len(data))
		}
		if vm != "" && want == nil {
			generation++
			if protocol == "mieru" || protocol == "vless" {
				if session != nil {
					checkProxySession(t, session, false)
					dial(t, credential, "p", false)
					checkProxySession(t, dial(t, control, "control", true), true)
					if bytes.Equal(credential, data) {
						t.Fatal("credential unchanged")
					}
				}
				credential = data
				session = dial(t, data, "p", true)
				checkProxySession(t, session, true)
				if protocol == "vless" {
					secrets = append(secrets, vlessID(t, data, "p"))
				}
				data = []byte(protocol)
			}
			if protocol == "hy2" {
				if credential != nil {
					probeHy2(t, vm, credential, false)
				}
				probeHy2(t, vm, data, true)
				credential = data
				data = []byte("ok")
			}
			base := filepath.Join(vm, "exchange", fmt.Sprint(generation))
			check(os.WriteFile(base+".tmp", data, 0600))
			check(os.Rename(base+".tmp", base))
			for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(50 * time.Millisecond) {
				if _, err := os.Stat(base + ".ok"); err == nil {
					break
				}
				if time.Now().After(deadline) {
					t.Fatal("guest traffic timeout")
				}
			}
		}

	}
	export(ownerclient.ErrWrongOwner)
	direct.Address = nodes[1].HTTPS
	export(ownerclient.ErrDenied)
	const rotatePath = api + "/p/rotate"
	post(0, rotatePath, "application/json", rotate, 403)
	checkpoint := func(i int) {
		id := ids[i]
		res, e := client.Get("https://" + nodes[i].HTTPS + "/admin/v1/trust/challenge")
		check(e)
		challenge, e := io.ReadAll(res.Body)
		res.Body.Close()
		check(e)
		proof := invoke("checkpoint", "-node", id, "-challenge", strings.TrimSpace(string(challenge)), "-ttl", "1m")
		post(i, "/admin/v1/trust/checkpoint", "application/jose", []byte(proof), 204)
	}
	for i := range ids {
		checkpoint(i)
	}
	export(nil)
	for _, i := range []int{0, 2, 0} {
		post(i, rotatePath, "application/json", rotate, 202)
	}
	select {
	case <-lost.rotated:
	case <-time.After(15 * time.Second):
		t.Fatal("rotation not committed")
	}
	request(1, "/api/v1/operations/rot", 200, "Applying")
	// Lose the rotation reply after runtime commit, as for creation.
	crashOwner()
	stopB = launch(1)
	request(1, "/api/v1/operations/rot", 200, "Applying")
	checkpoint(1)
	request(1, "/admin/v1/audit/rot", 200, `"stage":"recovery"`)
	for i := range nodes {
		request(i, "/api/v1/operations/rot", 200, "Applied")
	}
	export(nil)
	var revoked issued
	check(json.Unmarshal([]byte(invoke("revoke-grant", "-grant", "export")), &revoked))
	post(1, "/admin/v1/grants", "application/jose", []byte(revoked.Event), 204)
	export(ownerclient.ErrDenied)
	stopB(true)
	for _, i := range []int{0, 2} {
		req, err := http.NewRequest(http.MethodDelete, "https://"+nodes[i].HTTPS+api+"/p", bytes.NewReader(remove))
		check(err)
		req.Header.Set("Content-Type", "application/json")
		r, err := client.Do(req)
		check(err)
		r.Body.Close()
		if r.StatusCode != 202 {
			t.Fatalf("revoke: %d", r.StatusCode)
		}
		request(i, "/api/v1/operations/del", 200, "AcceptedLocally")
	}
	actual, err := gates[1].Observe(t.Context(), "p")
	check(err)
	if actual == nil || actual.Revoked || actual.Version != 2 {
		t.Fatal("offline owner changed runtime")
	}
	if protocol == "hy2" {
		probeHy2(t, vm, credential, true)
	}
	if protocol == "mieru" || protocol == "vless" {
		checkProxySession(t, session, true)
	}
	stopB = launch(1)
	for i := range nodes {
		request(i, "/api/v1/operations/del", 200, "Applied")
	}
	if protocol == "hy2" {
		probeHy2(t, vm, credential, false)
	}
	if protocol == "mieru" || protocol == "vless" {
		checkProxySession(t, session, false)
		dial(t, credential, "p", false)
		checkProxySession(t, dial(t, control, "control", true), true)
	}
	verify := func(c config) error {
		return exec.CommandContext(t.Context(), binary, "-verify-runtime", "-config", write("verify.json", marshal(c))).Run()
	}
	if verify(nodes[1]) == nil {
		t.Fatal("verified running owner")
	}
	stopA(true)
	next := []byte(invoke("assign-catalog", "-node", "c", "-version", "2", "-fenced-owner", "a", "-reconciled"))
	for _, i := range []int{1, 2} {
		post(i, catalogPath, "application/jose", next, 204)
		post(i, catalogPath, "application/jose", next, 204)
		post(i, catalogPath, "application/jose", initial, 409)
		request(i, catalogPath, 200, `"owner_id":"c"`)
	}
	// Seed the current Owner offline. The other replica has no user rows yet.
	stopC(true)
	catalogReg, e := trust.OpenRegistry(filepath.Join(nodes[2].DataDir, "trust.db"), "lab", root.Public().(ed25519.PublicKey))
	check(e)
	users, e := catalog.Open(t.Context(), catalogReg, "c")
	check(e)
	imported, e := users.Import(t.Context(), 2, catalog.Import{Source: "keys", LegacyID: "private-source-id", Name: "Ana"})
	check(e)
	check(catalogReg.Close())
	sensitive = append(sensitive, []byte("private-source-id"))
	stopC = launch(2)
	post(2, "/admin/v1/catalog/reconcile", "application/jose", initial, 409)
	post(2, "/admin/v1/catalog/reconcile", "application/jose", next, 204)
	reader := 1
	const usersPath = "/api/v1/users"
	userID := imported.ID
	readProof := func(grant issued, id, target string) string {
		res, e := client.Post("https://"+nodes[reader].HTTPS+usersPath+"/challenge", "application/json", nil)
		check(e)
		defer res.Body.Close()
		if res.StatusCode != 200 {
			t.Fatalf("catalog challenge %d", res.StatusCode)
		}
		var challenge struct{ Nonce string }
		check(json.NewDecoder(res.Body).Decode(&challenge))
		sig := sign(user, "avari-catalog-read-v1", ids[reader], id, challenge.Nonce, "GET", target)
		return "Avari " + base64.RawURLEncoding.EncodeToString(marshal([]string{challenge.Nonce, grant.Grant, sig}))
	}
	readUsers := func(target, proof string, want int) {
		t.Helper()
		req, e := http.NewRequest("GET", "https://"+nodes[reader].HTTPS+target, nil)
		check(e)
		if proof != "" {
			req.Header.Set("Authorization", proof)
		}
		res, e := client.Do(req)
		check(e)
		defer res.Body.Close()
		data, e := io.ReadAll(res.Body)
		check(e)
		assertClean(data)
		if res.StatusCode != want || res.Header.Get("Cache-Control") != "no-store" {
			t.Fatalf("catalog read: got %d want %d", res.StatusCode, want)
		}
		if want == 200 && (bytes.Contains(data, []byte(`"stale":true`)) || !bytes.Contains(data, []byte(`"name":"Ana"`))) {
			t.Fatal("unexpected page")
		}
	}
	waitProjection := func(target string, grant issued, id string, want ...string) {
		t.Helper()
		for deadline := time.Now().Add(12 * time.Second); time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
			req, e := http.NewRequest("GET", "https://"+nodes[reader].HTTPS+target, nil)
			check(e)
			req.Header.Set("Authorization", readProof(grant, id, target))
			res, e := client.Do(req)
			if e != nil {
				continue
			}
			data, e := io.ReadAll(res.Body)
			res.Body.Close()
			check(e)
			assertClean(data)
			if res.StatusCode != 200 || bytes.Contains(data, []byte(`"stale":true`)) {
				continue
			}
			ok := true
			for _, text := range want {
				if !bytes.Contains(data, []byte(text)) {
					ok = false
					break
				}
			}
			if ok {
				return
			}
		}
		t.Fatal("replica projection did not converge")
	}
	replicated := false
	readUsers(usersPath, "", 403)
	for _, role := range []string{"web-admin", "desktop-admin"} {
		for _, action := range []string{"list", "get"} {
			id := role + "-" + action
			target := usersPath + "?limit=1"
			flags := []string{"-grant", id, "-node", "c", "-catalog-epoch", "2", "-role", role, "-scope", action, "-subject", subjectPath, "-ttl", "10m"}
			reader = 1
			want := 200
			if action == "get" {
				target = usersPath + "/" + userID
				flags = append(flags, "-user", userID)
				reader = 2
			}
			var issuedRead issued
			check(json.Unmarshal([]byte(invoke("issue-catalog-grant", flags...)), &issuedRead))
			sensitive = append(sensitive, []byte(issuedRead.Grant))
			readUsers(target, readProof(issuedRead, id, target), 403)
			post(reader, "/admin/v1/grants", "application/jose", []byte(issuedRead.Event), 204)
			readUsers(usersPath, readProof(issuedRead, id, target), 403)
			if action == "get" {
				readUsers(usersPath, readProof(issuedRead, id, usersPath), 403)
			}
			if !replicated && reader == 1 {
				waitProjection(target, issuedRead, id, `"name":"Ana"`)
				replicated = true
			}
			proof := readProof(issuedRead, id, target)
			readUsers(target, proof, want)
			readUsers(target, proof, 403)
			var withdrawn issued
			check(json.Unmarshal([]byte(invoke("revoke-grant", "-grant", id)), &withdrawn))
			post(reader, "/admin/v1/grants", "application/jose", []byte(withdrawn.Event), 204)
			readUsers(target, readProof(issuedRead, id, target), 403)
		}
	}
	const createGrantID = "catalog-create"
	const createOperation = "catalog-create-op"
	var createGrant issued
	check(json.Unmarshal([]byte(invoke("issue-catalog-grant", "-grant", createGrantID, "-node", "c", "-catalog-epoch", "2", "-role", "web-admin", "-scope", "create", "-subject", subjectPath, "-ttl", "10m")), &createGrant))
	catalogSignature := sign(user, "avari-catalog-command-v1", createGrantID, createOperation, "c", 2, "create", "", 0, "Boris")
	sensitive = append(sensitive, []byte(createGrant.Grant), []byte(catalogSignature))
	command := marshal(map[string]any{"owner_id": "c", "catalog_epoch": 2, "operation_id": createOperation, "name": "Boris", "envelope": marshal([]string{createGrant.Grant, catalogSignature})})
	post(1, usersPath, "application/json", command, 403)
	post(1, "/admin/v1/grants", "application/jose", []byte(createGrant.Event), 204)
	post(1, usersPath, "application/json", command, 202)
	const operationPath = "/api/v1/operations/" + createOperation
	request(1, operationPath+"?kind=catalog", 200, `"user_result":`)
	request(2, operationPath+"?kind=catalog", 200, `"user_result":`)
	request(2, operationPath, 404, "")
	post(2, usersPath, "application/json", command, 202)
	request(2, operationPath+"?kind=catalog", 200, `"status":"Applied"`)
	var verifyGrant issued
	check(json.Unmarshal([]byte(invoke("issue-catalog-grant", "-grant", "post-create-list", "-node", "c", "-catalog-epoch", "2", "-role", "web-admin", "-scope", "list", "-subject", subjectPath, "-ttl", "10m")), &verifyGrant))
	sensitive = append(sensitive, []byte(verifyGrant.Grant))
	post(1, "/admin/v1/grants", "application/jose", []byte(verifyGrant.Event), 204)
	reader = 1
	waitProjection(usersPath+"?limit=100", verifyGrant, "post-create-list", `"name":"Ana"`, `"name":"Boris"`)
	stopC(true)
	retired := invoke("revoke", "-node", "c", "-version", "2")
	post(1, "/admin/v1/membership", "application/jose", []byte(retired), 204)
	request(1, catalogPath, 503, "")
	post(1, catalogPath, "application/jose", initial, 409)
	stopB(true)
	if vm == "" {
		check(verify(nodes[1]))
		check(gates[1].Ensure(t.Context(), "extra", profiles.Profile{ID: "extra", OwnerID: "b", Protocol: "awg", Version: 1}))
	}
	out, err := exec.CommandContext(t.Context(), binary, "-verify-runtime", "-config", write("extra.json", marshal(nodes[1]))).CombinedOutput()
	if err == nil || !bytes.Contains(out, []byte("runtime profile count mismatch")) {
		t.Fatal("extra runtime profile not detected")
	}
	wrong := nodes[1]
	wrong.Socket = nodes[0].Socket
	if verify(wrong) == nil {
		t.Fatal("verified missing runtime profile")
	}
	export(ownerclient.ErrUnavailable)
	if got := lost.calls.Load(); got != 3 {
		t.Fatalf("Ensure called %d times", got)
	}
	want := profiles.Profile{ID: "p", OwnerID: "b", Protocol: protocol, Version: 3, RotatedAt: 2, Revoked: true}
	for i, c := range nodes {
		files, err := os.ReadDir(c.DataDir)
		check(err)
		for _, file := range files {
			if file.IsDir() {
				continue
			}
			raw, err := os.ReadFile(filepath.Join(c.DataDir, file.Name()))
			check(err)
			for _, secret := range secrets {
				if bytes.Contains(raw, secret) {
					t.Fatalf("VLESS credential in node %d storage", i)
				}
			}
			if bytes.Contains(raw, token) || bytes.Contains(raw, encodedToken) {
				t.Fatalf("export token in node %d storage", i)
			}
		}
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
		assertClean(marshal(events))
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
}

// Hold the first successful Ensure after commit. The test kills only the
// owner process, leaving the independent runtime intact and no response sent.
type heldReply struct {
	runtime.Gate
	committed chan struct{}
	rotated   chan struct{}
	calls     atomic.Int32
}

func (g *heldReply) Ensure(ctx context.Context, id string, p profiles.Profile) error {
	n := g.calls.Add(1)
	if err := g.Gate.Ensure(ctx, id, p); err != nil {
		return err
	}
	if n == 2 {
		close(g.rotated)
		<-ctx.Done()
		return ctx.Err()
	}
	if n == 1 {
		close(g.committed)
		<-ctx.Done()
		return ctx.Err()
	}
	return nil
}

type labPort struct{ runtime.Gate }

func (labPort) Protocols() []string { return []string{"awg"} }

type exportPort struct {
	labPort
	token     []byte
	inventory *fakegate.Gate
}

func (p exportPort) Export(ctx context.Context, want profiles.Profile) ([]byte, error) {
	actual, err := p.Observe(ctx, want.ID)
	if err != nil || actual == nil || *actual != want || want.Revoked {
		return nil, errors.New("unavailable")
	}
	return p.token, nil
}

// vmPort delays Ensure acknowledgements but forwards exports to the actual adapter.
type vmPort struct {
	labPort
	client *runtimeport.Client
}

func (v vmPort) Export(ctx context.Context, p profiles.Profile) ([]byte, error) {
	return v.client.Export(ctx, p)
}

func (v vmPort) Protocols() []string {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	caps, err := v.client.Capabilities(ctx)
	if err != nil {
		return nil
	}
	return caps.Protocols
}

func (p exportPort) ProfileCount(ctx context.Context) (int64, error) {
	return p.inventory.ProfileCount(ctx)
}
func (v vmPort) ProfileCount(ctx context.Context) (int64, error) {
	return v.client.ProfileCount(ctx)
}
