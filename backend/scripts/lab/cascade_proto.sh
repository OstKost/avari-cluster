#!/bin/bash
set -Eeuo pipefail
[[ $(cat /var/lib/cloud/data/instance-id) =~ ^avari-[a-f0-9]{32}$ && $(uname -m) == aarch64 && -c /dev/ttyAMA0 ]] || exit 1
systemctl mask --runtime --now serial-getty@ttyAMA0.service
umask 077
exec >/run/avari-cascade.log 2>&1
finish(){
 trap - EXIT
 if [ "$1" != 0 ]; then tail -120 /run/avari-cascade.log >/dev/ttyAMA0 || true; printf '\nAVARI_DIRECT FAILED %d\n' "$2" >/dev/ttyAMA0; fi
 systemctl --no-block poweroff
}
trap 'finish "$?" "${failed:-$LINENO}"' EXIT
trap 'failed=$LINENO' ERR
mkdir /run/lab-seed
mount -t iso9660 -o ro,nosuid,nodev,noexec /dev/disk/by-label/cidata /run/lab-seed
proto=$(cat /run/lab-seed/proto)
[[ $proto == hy2 || $proto == mieru ]]
bin=/root/runtime
probe=/root/cascade-probe
install -m 700 /run/lab-seed/runtime "$bin"
install -m 700 /run/lab-seed/cascade-probe "$probe"
base=$(mktemp -d /run/avari-cascade.XXXXXXXX)
chmod 711 "$base"
cd "$base"
cleanup(){
 for p in "${exit_pids[@]}" "$entry_pid" "${resp_pids[@]}"; do [ -n "${p:-}" ] && kill "$p" 2>/dev/null || true; done
 wait 2>/dev/null || true
 for ns in client server exit1 exit2; do ip netns del "$ns" 2>/dev/null || true; done
 rm -rf "$base"
}
trap 'rc=$?; line=${failed:-$LINENO}; cleanup; finish "$rc" "$line"' EXIT
for ns in client server exit1 exit2; do ip netns add "$ns"; ip -n "$ns" link set lo up; done
ip -n server link add s1 type veth peer name eth0 netns client
ip -n server addr add 192.0.1.1/24 dev s1
ip -n server link set s1 up
ip -n client addr add 192.0.1.2/24 dev eth0
ip -n client link set eth0 up
ip -n client route add 192.0.2.100/32 via 192.0.1.1
ip -n server addr add 192.0.2.100/32 dev lo
for i in 1 2; do
 ns=exit$i
 ip -n server link add "e$i" type veth peer name "w$i" netns "$ns"
 ip -n server addr add "10.200.$i.1/24" dev "e$i"
 ip -n server link set "e$i" up
 ip -n "$ns" addr add "10.200.$i.2/24" dev "w$i"
 ip -n "$ns" link set "w$i" up
done
ip -n server addr add 10.90.0.20/32 dev lo
ip -n server addr add 10.90.0.30/32 dev lo
ip -n server addr add 10.90.0.53/32 dev lo
for i in 1 2; do ip -n "exit$i" addr add 10.90.0.10/32 dev lo; done
# Responders: HTTP, UDP/53, and DNS A.
cat >responder.py <<'PY'
import socket, struct, sys, threading
name, host = sys.argv[1], sys.argv[2]
dns_ip = sys.argv[3] if len(sys.argv) > 3 else host
def tcp_loop():
    s = socket.socket(socket.AF_INET, socket.SOCK_STREAM)
    s.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
    s.bind((host, 8080))
    s.listen(32)
    while True:
        c, _ = s.accept()
        try:
            data = c.recv(4096)
            path = data.split()[1].decode() if len(data.split()) > 1 else "/"
            body = b"ok\n" if path == "/health" else (name + "\n").encode()
            c.sendall(b"HTTP/1.1 200 OK\r\nContent-Length: " + str(len(body)).encode() + b"\r\nConnection: close\r\n\r\n" + body)
        except Exception:
            pass
        finally:
            c.close()
def parse_qname(data):
    off = 12
    labels = []
    while off < len(data) and data[off] != 0:
        l = data[off]; off += 1
        labels.append(data[off:off+l].decode(errors="ignore")); off += l
    return ".".join(labels), off + 5
def dns_reply(data):
    qname, qend = parse_qname(data)
    question = data[12:qend]
    header = data[:2] + b"\x81\x80" + b"\x00\x01\x00\x01\x00\x00\x00\x00"
    answer = b"\xc0\x0c" + b"\x00\x01\x00\x01" + struct.pack("!I", 60) + b"\x00\x04" + socket.inet_aton(dns_ip)
    return header + question + answer
def udp_loop():
    u = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
    u.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
    u.bind((host, 53))
    while True:
        data, addr = u.recvfrom(512)
        if len(data) >= 12 and data[2] & 0x80 == 0:
            u.sendto(dns_reply(data), addr)
        else:
            u.sendto((name + "\n").encode(), addr)
threading.Thread(target=udp_loop, daemon=True).start()
tcp_loop()
PY
chmod 644 responder.py
resp_pids=()
for spec in exit1:exit-1:10.90.0.10:10.90.0.10 exit2:exit-2:10.90.0.10:10.90.0.10 server:direct:10.90.0.20:10.90.0.20 server:direct:10.90.0.30:10.90.0.30 server:dns-direct:10.90.0.53:10.90.0.30; do
 IFS=: read -r ns name host dns_ip <<<"$spec"
 ip netns exec "$ns" python3 -u "$base/responder.py" "$name" "$host" "$dns_ip" >/dev/null 2>&1 &
 resp_pids+=($!)
done
# Runtime directories, key and protocol identity.
install -d -m 700 /etc/avari-cascade /root/cascade
install -d -m 755 /run/avari-entry /run/avari-exit1 /run/avari-exit2
install -d -m 700 /run/avari-entry-state /run/avari-exit1-state /run/avari-exit2-state
head -c 32 /dev/urandom >/etc/avari-cascade/key
chmod 600 /etc/avari-cascade/key
if [[ $proto == hy2 ]]; then
 openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -nodes -days 1 \
  -subj /CN=hy2.test -addext subjectAltName=DNS:hy2.test -keyout "/root/cascade/tls.key" -out "/root/cascade/cert.pem" >/dev/null 2>&1
 chmod 644 "/root/cascade/cert.pem"
 chmod 600 "/root/cascade/tls.key"
 printf 'svc-token-1' >/etc/avari-cascade/token1
 printf 'svc-token-2' >/etc/avari-cascade/token2
 chmod 600 /etc/avari-cascade/token1 /etc/avari-cascade/token2
else
 printf '{"cascade-exit":"secret1"}' >/etc/avari-cascade/auth1.json
 printf '{"cascade-exit":"secret2"}' >/etc/avari-cascade/auth2.json
 chmod 600 /etc/avari-cascade/auth1.json /etc/avari-cascade/auth2.json
fi
cat >/root/cascade.json <<JSON
{
 "cascade_id": "$proto-cascade",
 "protocol": "$proto",
 "policy": {"version": 1, "rules": [
  {"kind": "domain-suffix", "value": "direct.example.test", "action": "Direct"},
  {"kind": "domain-suffix", "value": "cascade.example.test", "action": "Cascade"},
  {"kind": "ip-cidr", "value": "10.90.0.20/32", "action": "Direct"},
  {"kind": "ip-cidr", "value": "10.90.0.53/32", "action": "Direct"},
  {"kind": "port", "value": "53", "action": "Cascade"},
  {"kind": "transport", "value": "udp", "action": "Cascade"}
 ]},
 "exits": [
JSON
if [[ $proto == hy2 ]]; then
cat >>/root/cascade.json <<JSON
  {"id": "exit-1", "probe_url": "http://10.90.0.10:8080/health", "tunnel": {"server": "10.200.1.2:24443", "auth": "svc-token-1", "server_name": "hy2.test", "ca_file": "/root/cascade/cert.pem"}},
  {"id": "exit-2", "probe_url": "http://10.90.0.10:8080/health", "tunnel": {"server": "10.200.2.2:24443", "auth": "svc-token-2", "server_name": "hy2.test", "ca_file": "/root/cascade/cert.pem"}}
 ],
 "dns": {"listen": "127.0.0.1:53", "direct_upstream": "10.90.0.53:53", "cascade_upstream": "10.90.0.10:53"}
}
JSON
else
cat >>/root/cascade.json <<JSON
  {"id": "exit-1", "probe_url": "http://10.90.0.10:8080/health", "tunnel": {"server": "10.200.1.2:24444", "user": "cascade-exit", "password": "secret1"}},
  {"id": "exit-2", "probe_url": "http://10.90.0.10:8080/health", "tunnel": {"server": "10.200.2.2:24444", "user": "cascade-exit", "password": "secret2"}}
 ],
 "dns": {"listen": "127.0.0.1:53", "direct_upstream": "10.90.0.53:53", "cascade_upstream": "10.90.0.10:53"}
}
JSON
fi
chmod 600 /root/cascade.json
# RuntimePort helper.
cat >rt.py <<'PY'
import base64,http.client,json,socket,sys
path, action, body_path = sys.argv[1:4]
body = open(body_path, "rb").read() if body_path != "-" else b"{}"
c=http.client.HTTPConnection("localhost",timeout=10)
c.sock=socket.socket(socket.AF_UNIX); c.sock.settimeout(10); c.sock.connect(path)
c.request("POST","/runtime/v1/"+action,body,{"Content-Type":"application/json"})
r=c.getresponse(); data=r.read()
if r.status not in (200,204):
    sys.stderr.write("runtime %s -> %d %s\n" % (action, r.status, data[:200])); sys.exit(1)
if action == "export":
    data = base64.b64decode(json.loads(data))
sys.stdout.buffer.write(data)
PY
chmod 755 rt.py
nodecall(){
 setpriv --reuid=65534 --regid=65534 --clear-groups python3 "$base/rt.py" /run/avari-entry/runtime.sock "$@"
}
# Exit runtime launcher.
exit_pids=()
start_exit(){
 local i=$1
 local extra=()
 if [[ $proto == hy2 ]]; then
  extra=(-hy2-listen "10.200.$i.2:24443" -hy2-endpoint "10.200.$i.2:24443" -hy2-name hy2.test -hy2-cert "/root/cascade/cert.pem" -hy2-key "/root/cascade/tls.key" -hy2-allow 10.90.0.0/24 -hy2-service-token-file "/etc/avari-cascade/token$i")
 else
  extra=(-mieru-listen "10.200.$i.2:24444" -mieru-endpoint "10.200.$i.2:24444" -mieru-allow 10.90.0.0/24 -mieru-service-auth-file "/etc/avari-cascade/auth$i.json")
 fi
 ip netns exec "exit$i" "$bin" -owner b -node-uid 65534 -vault-key /etc/avari-cascade/key \
  -state "/run/avari-exit$i-state" -socket "/run/avari-exit$i/runtime.sock" "${extra[@]}" &
 exit_pids[$i]=$!
 for n in {1..100}; do
  [[ -S "/run/avari-exit$i/runtime.sock" ]] && kill -0 "${exit_pids[$i]}" && return 0
  sleep .1
 done
 return 1
}
start_exit 1
start_exit 2
# Entry runtime with client-facing protocol server and cascade router.
entry_pid=
start_entry(){
 local extra=()
 if [[ $proto == hy2 ]]; then
  extra=(-hy2-listen 192.0.2.100:24443 -hy2-endpoint 192.0.2.100:24443 -hy2-name hy2.test -hy2-cert "/root/cascade/cert.pem" -hy2-key "/root/cascade/tls.key" -hy2-allow 10.90.0.0/24)
 else
  extra=(-mieru-listen 192.0.2.100:24444 -mieru-endpoint 192.0.2.100:24444 -mieru-allow 10.90.0.0/24)
 fi
 ip netns exec server "$bin" -owner b -node-uid 65534 -vault-key /etc/avari-cascade/key \
  -state /run/avari-entry-state -socket /run/avari-entry/runtime.sock -cascade-config /root/cascade.json "${extra[@]}" &
 entry_pid=$!
 for n in {1..150}; do
  kill -0 "$entry_pid" 2>/dev/null || return 1
  if [[ -S /run/avari-entry/runtime.sock ]] && printf '{}' >caps.json && chmod 644 caps.json && nodecall capabilities caps.json >caps.out 2>/dev/null; then
   grep -q '"cascade":true' caps.out && return 0
  fi
  sleep .1
 done
 return 1
}
start_entry
cat >apply.json <<'JSON'
{"operation_id":"cascade-op-1","cascade_id":"PROTO-cascade","version":1,"policy_version":1,"protocol":"PROTO",
 "exits":[{"id":"exit-1","priority":1,"enabled":true},{"id":"exit-2","priority":2,"enabled":true}],
 "health":{"interval":1000000000,"timeout":1000000000,"unhealthy_threshold":1,"healthy_threshold":1,"cooldown":3000000000}}
JSON
sed -i "s/PROTO/$proto/g" apply.json
chmod 644 apply.json
printf '{"cascade_id":"%s-cascade"}' "$proto" >observe.json
chmod 644 observe.json
nodecall cascade/apply apply.json -
nodecall cascade/observe observe.json >obs.json
python3 - <<'PY'
import json
o=json.load(open("obs.json"))
assert o["status"]=="active" and o["active_exit"]=="exit-1", o
print("cascade initial active", o["active_exit"])
PY
# Create/export client profile through Entry runtime.
cat >profile.json <<JSON
{"operation_id":"alice1","profile":{"ID":"alice","OwnerID":"b","Protocol":"$proto","Version":1,"Revoked":false}}
JSON
chmod 644 profile.json
cat >profile-only.json <<JSON
{"ID":"alice","OwnerID":"b","Protocol":"$proto","Version":1,"Revoked":false}
JSON
chmod 644 profile-only.json
nodecall ensure profile.json -
nodecall export profile-only.json >client.json
cp client.json client.before
probe(){
 local target=$1 expect=$2 udp=${3:-0}
 ip netns exec client env AVARI_CASCADE_PROTO="$proto" AVARI_CASCADE_CONFIG="$base/client.json" \
  AVARI_CASCADE_CA="/root/cascade/cert.pem" AVARI_CASCADE_TARGET="$target" AVARI_CASCADE_EXPECT="$expect" \
  AVARI_CASCADE_UDP="$udp" "$probe" -test.run '^TestCascadeProbe$' >/run/probe.log 2>&1 || { cat /run/probe.log >/dev/ttyAMA0; return 1; }
}
probe 10.90.0.10:8080 exit-1
probe 10.90.0.20:8080 direct
probe 10.90.0.10:53 exit-1 1
probe 10.90.0.20:53 direct 1
probe direct.example.test:8080 direct
probe cascade.example.test:8080 exit-1
# Fail exit-1 -> failover to exit-2.
kill -KILL "${exit_pids[1]}" || true
wait "${exit_pids[1]}" 2>/dev/null || true
t0=$(date +%s%3N)
for i in {1..100}; do
 if probe 10.90.0.10:8080 exit-2 2>/dev/null; then break; fi
 sleep .1
done
t1=$(date +%s%3N)
probe 10.90.0.10:8080 exit-2
probe cascade.example.test:8080 exit-2
printf 'AVARI_CASCADE RECOVERY_MS %s\n' "$((t1-t0))" >/dev/ttyAMA0
nodecall cascade/observe observe.json >obs.json
python3 - <<'PY'
import json
o=json.load(open("obs.json"))
assert o["status"]=="active" and o["active_exit"]=="exit-2" and o["last_switch_reason"]=="failover", o
PY
# Restore exit-1: sticky, no failback.
start_exit 1
sleep 3
probe 10.90.0.10:8080 exit-2
nodecall cascade/observe observe.json >obs.json
python3 - <<'PY'
import json
o=json.load(open("obs.json"))
assert o["active_exit"]=="exit-2", o
PY
# Fail exit-2: failover returns to the recovered exit-1.
kill -KILL "${exit_pids[2]}" || true
wait "${exit_pids[2]}" 2>/dev/null || true
for i in {1..100}; do
 nodecall cascade/observe observe.json >obs.json
 ae=$(python3 -c 'import json;o=json.load(open("obs.json"));print(o.get("active_exit",""))')
 [ "$ae" = exit-1 ] && break
 sleep .1
done
nodecall cascade/observe observe.json >obs.json
python3 - <<'PY'
import json
o=json.load(open("obs.json"))
assert o["status"]=="active" and o["active_exit"]=="exit-1", o
PY
probe 10.90.0.10:8080 exit-1
# Fail exit-1 too: all exits down -> fail closed; Direct IP/domain still work.
kill -KILL "${exit_pids[1]}" || true
wait "${exit_pids[1]}" 2>/dev/null || true
for i in {1..100}; do
 nodecall cascade/observe observe.json >obs.json
 st=$(python3 -c 'import json;o=json.load(open("obs.json"));print(o["status"])')
 [ "$st" = unavailable ] && break
 sleep .1
done
nodecall cascade/observe observe.json >obs.json
python3 - <<'PY'
import json
o=json.load(open("obs.json"))
assert o["status"]=="unavailable" and not o.get("active_exit"), o
PY
if probe 10.90.0.10:8080 exit-1 2>/dev/null; then false; fi
probe 10.90.0.20:8080 direct
probe direct.example.test:8080 direct
if probe cascade.example.test:8080 exit-1 2>/dev/null; then false; fi
# Restore exit-1: recovery; client profile unchanged.
start_exit 1
for i in {1..100}; do
 if probe 10.90.0.10:8080 exit-1 2>/dev/null; then break; fi
 sleep .1
done
probe 10.90.0.10:8080 exit-1
probe cascade.example.test:8080 exit-1
nodecall export profile-only.json >client.after
cmp client.before client.after
if [[ $proto == hy2 ]]; then printf '\nAVARI_DIRECT CASCADE_HY2\n' >/dev/ttyAMA0; else printf '\nAVARI_DIRECT CASCADE_MIERU\n' >/dev/ttyAMA0; fi
