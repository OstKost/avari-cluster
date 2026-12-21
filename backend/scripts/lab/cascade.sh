#!/bin/bash
set -Eeuo pipefail
[[ $(cat /var/lib/cloud/data/instance-id) =~ ^avari-[a-f0-9]{32}$ && $(uname -m) == aarch64 && -c /dev/ttyAMA0 ]] || exit 1
systemctl mask --runtime --now serial-getty@ttyAMA0.service
umask 077
exec >/run/avari-cascade.log 2>&1
finish(){
 trap - EXIT
 if [ "$1" != 0 ]; then tail -80 /run/avari-cascade.log >/dev/ttyAMA0 || true; printf '\nAVARI_DIRECT FAILED %d\n' "$2" >/dev/ttyAMA0; fi
 systemctl --no-block poweroff
}
trap 'finish "$?" "${failed:-$LINENO}"' EXIT
trap 'failed=$LINENO' ERR
mkdir /run/lab-seed
mount -t iso9660 -o ro,nosuid,nodev,noexec /dev/disk/by-label/cidata /run/lab-seed
bin=/root/runtime
install -m 700 /run/lab-seed/runtime "$bin"
base=$(mktemp -d /run/avari-cascade.XXXXXXXX)
chmod 711 "$base"
cd "$base"
mkdir state
pid=
http_pids=()
udp_pids=()
rtpid=
echo_pids=()
cleanup(){
 for p in "${rtpid}" "${http_pids[@]}" "${udp_pids[@]}" "${echo_pids[@]}"; do [ -n "$p" ] && kill "$p" 2>/dev/null || true; done
 wait 2>/dev/null || true
 for ns in alice server exit1 exit2; do ip netns del "$ns" 2>/dev/null || true; done
 rm -rf "$base"
}
trap 'rc=$?; line=${failed:-$LINENO}; cleanup; finish "$rc" "$line"' EXIT
for ns in alice server exit1 exit2; do ip netns add "$ns"; ip -n "$ns" link set lo up; done
server(){ ip netns exec server "$@"; }
# Client WAN link to Entry endpoint 192.0.2.100:51820.
ip -n server link add s1 type veth peer name eth0 netns alice
ip -n server addr add 192.0.1.1/24 dev s1
ip -n server link set s1 up
ip -n alice addr add 192.0.1.2/24 dev eth0
ip -n alice link set eth0 up
ip -n alice route add 192.0.2.100/32 via 192.0.1.1
ip -n server addr add 192.0.2.100/32 dev lo
# Exit links and real AWG Entry<->Exit tunnels.
for i in 1 2; do
 ns=exit$i
 ip -n server link add "e$i" type veth peer name "w$i" netns "$ns"
 ip -n server addr add "10.200.$i.1/24" dev "e$i"
 ip -n server link set "e$i" up
 ip -n "$ns" addr add "10.200.$i.2/24" dev "w$i"
 ip -n "$ns" link set "w$i" up
 ip netns exec "$ns" sysctl -qw net.ipv4.ip_forward=1
 ip netns exec "$ns" sysctl -qw net.ipv4.conf.all.rp_filter=0
 ip netns exec "$ns" sysctl -qw net.ipv4.conf.default.rp_filter=0
done
ip netns exec server sysctl -qw net.ipv4.ip_forward=1
ip netns exec server sysctl -qw net.ipv4.conf.all.rp_filter=0
ip netns exec server sysctl -qw net.ipv4.conf.default.rp_filter=0
ip netns exec server sysctl -qw net.ipv4.conf.all.accept_local=1
ip netns exec alice sysctl -qw net.ipv4.conf.all.rp_filter=0
ip -n server addr add 10.90.0.20/32 dev lo
ip -n server addr add 10.90.0.30/32 dev lo
ip -n server addr add 10.90.0.53/32 dev lo
for i in 1 2; do ip -n "exit$i" addr add 10.90.0.10/32 dev lo; done
# Keys for Entry<->Exit AWG tunnels.
for i in 1 2; do
 awg genkey >"entry$i.key"
 awg genkey >"exit$i.key"
 entry_pub=$(awg pubkey <"entry$i.key")
 exit_pub=$(awg pubkey <"exit$i.key")
 cat >"exit$i.conf" <<CONF
[Interface]
PrivateKey = $(cat "exit$i.key")
ListenPort = 51820
Jc = 4
Jmin = 40
Jmax = 70
S1 = 16
S2 = 32
H1 = 101
H2 = 102
H3 = 103
H4 = 104

[Peer]
PublicKey = $entry_pub
AllowedIPs = 10.77.$((i+1)).2/32
CONF
 cat >"ce$i.conf" <<CONF
[Interface]
PrivateKey = $(cat "entry$i.key")
Jc = 4
Jmin = 40
Jmax = 70
S1 = 16
S2 = 32
H1 = 101
H2 = 102
H3 = 103
H4 = 104

[Peer]
PublicKey = $exit_pub
Endpoint = 10.200.$i.2:51820
AllowedIPs = 10.90.0.10/32
PersistentKeepalive = 25
CONF
 ip -n "exit$i" link add "ex$i" type amneziawg
 ip netns exec "exit$i" awg setconf "ex$i" "exit$i.conf"
 ip -n "exit$i" addr add "10.77.$((i+1)).1/24" dev "ex$i"
 ip -n "exit$i" link set "ex$i" up
 ip -n server link add "ce$i" type amneziawg
 ip netns exec server awg setconf "ce$i" "ce$i.conf"
 ip -n server addr add "10.77.$((i+1)).2/32" dev "ce$i"
 ip -n server link set "ce$i" up
done
# Entry NAT for cascade interfaces (real forwarded traffic).
ip netns exec server nft -f - <<'NFT'
table inet lab_nat {
 chain postrouting {
  type nat hook postrouting priority srcnat; policy accept;
  oifname "ce1" masquerade
  oifname "ce2" masquerade
 }
}
NFT
# Exit/Direct HTTP and UDP responders.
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
for spec in exit1:exit-1:10.90.0.10:10.90.0.10 exit2:exit-2:10.90.0.10:10.90.0.10 server:direct:10.90.0.20:10.90.0.20 server:direct:10.90.0.30:10.90.0.30 server:dns-direct:10.90.0.53:10.90.0.30; do
 IFS=: read -r ns name host dns_ip <<<"$spec"
 ip netns exec "$ns" python3 -u "$base/responder.py" "$name" "$host" "$dns_ip" >/dev/null 2>&1 &
 http_pids+=($!)
done
# Cascade runtime configuration (no secrets: only interfaces and probes).
cat >/root/cascade.json <<'JSON'
{
 "cascade_id": "awg-cascade",
 "protocol": "awg",
 "policy": {"version": 1, "rules": [
  {"kind": "domain-suffix", "value": "direct.example.test", "action": "Direct"},
  {"kind": "domain-suffix", "value": "cascade.example.test", "action": "Cascade"},
  {"kind": "ip-cidr", "value": "10.200.0.0/16", "action": "Direct"},
  {"kind": "ip-cidr", "value": "192.0.1.0/24", "action": "Direct"},
  {"kind": "ip-cidr", "value": "10.77.0.0/16", "action": "Direct"},
  {"kind": "ip-cidr", "value": "10.90.0.20/32", "action": "Direct"},
  {"kind": "ip-cidr", "value": "10.90.0.53/32", "action": "Direct"},
  {"kind": "port", "value": "53", "action": "Cascade"},
  {"kind": "transport", "value": "udp", "action": "Cascade"}
 ]},
 "exits": [
  {"id": "exit-1", "interface": "ce1", "probe_url": "http://10.90.0.10:8080/health"},
  {"id": "exit-2", "interface": "ce2", "probe_url": "http://10.90.0.10:8080/health"}
 ],
 "dns": {"listen": "10.77.0.1:53", "direct_upstream": "10.90.0.53:53", "cascade_upstream": "10.90.0.10:53"}
}
JSON
chmod 600 /root/cascade.json
# Client profile helper (runtime v1 + cascade).
cat >rt.py <<'PY'
import base64,http.client,json,socket,sys
path, action, body_path = sys.argv[1:4]
body = open(body_path, "rb").read() if body_path != "-" else b"{}"
c=http.client.HTTPConnection("localhost",timeout=10)
c.sock=socket.socket(socket.AF_UNIX)
c.sock.settimeout(10)
c.sock.connect(path)
c.request("POST","/runtime/v1/"+action,body,{"Content-Type":"application/json"})
r=c.getresponse()
data=r.read()
if r.status not in (200,204):
    sys.stderr.write("runtime %s -> %d %s\n" % (action, r.status, data[:200]))
    sys.exit(1)
if action == "export":
    data = base64.b64decode(json.loads(data))
sys.stdout.buffer.write(data)
PY
chmod 755 rt.py
nodecall(){
 setpriv --reuid=65534 --regid=65534 --clear-groups python3 "$base/rt.py" "$base/runtime.sock" "$@"
}
# Entry runtime with real AWG server + cascade driver.
head -c 32 /dev/urandom >key
awg genkey >server.key
pub=$(awg pubkey <server.key)
{
 echo '[Interface]'
 printf 'PrivateKey = %s\n' "$(cat server.key)"
 echo 'ListenPort = 51820'
 echo 'Jc = 4
Jmin = 40
Jmax = 70
S1 = 16
S2 = 32
H1 = 101
H2 = 102
H3 = 103
H4 = 104'
} >server.conf
interface(){
 ip -n server link add avtest type amneziawg
 server awg setconf avtest server.conf
 ip -n server addr add 10.77.0.1/24 dev avtest
 ip -n server link set avtest up
}
interface
runtime_args=(-observer-uid 65533 -owner b -node-uid 65534 -vault-key "$base/key" -interface avtest -public-key "$pub"
 -endpoint 192.0.2.100:51820 -pool 10.77.0.0/24 -route 10.90.0.0/24 -awg "$(command -v awg)"
 -cascade-config /root/cascade.json)
start_runtime(){
 ip netns exec server "$bin" "${runtime_args[@]}" -state "$base/state" -socket "$base/runtime.sock" &
 rtpid=$!
 for i in {1..150}; do
  kill -0 "$rtpid" 2>/dev/null || return 1
  if [ -S runtime.sock ] && printf '{}' >caps.json && chmod 644 caps.json && nodecall capabilities caps.json >caps.out 2>/dev/null; then
   grep -q '"cascade":true' caps.out && return 0
  fi
  sleep .1
 done
 return 1
}
start_runtime
# Apply cascade version 1 and verify initial active exit.
cat >apply.json <<'JSON'
{"operation_id":"cascade-op-1","cascade_id":"awg-cascade","version":1,"policy_version":1,"protocol":"awg",
 "exits":[{"id":"exit-1","priority":1,"enabled":true},{"id":"exit-2","priority":2,"enabled":true}],
 "health":{"interval":1000000000,"timeout":500000000,"unhealthy_threshold":1,"healthy_threshold":1,"cooldown":3000000000}}
JSON
chmod 644 apply.json
nodecall cascade/apply apply.json -
printf '{"cascade_id":"awg-cascade"}' >observe.json
chmod 644 observe.json
nodecall cascade/observe observe.json >obs.json
python3 - <<'PY'
import json
o=json.load(open("obs.json"))
assert o["status"]=="active" and o["active_exit"]=="exit-1", o
print("cascade initial active", o["active_exit"])
PY
# Create/export client profile through runtime (profile must stay unchanged).
cat >profile.json <<'JSON'
{"operation_id":"alice1","profile":{"ID":"alice","OwnerID":"b","Protocol":"awg","Version":1,"Revoked":false}}
JSON
chmod 644 profile.json
cat >profile-only.json <<'JSON'
{"ID":"alice","OwnerID":"b","Protocol":"awg","Version":1,"Revoked":false}
JSON
chmod 644 profile-only.json
nodecall ensure profile.json -
nodecall export profile-only.json >alice.conf
cp alice.conf alice.before
ip netns exec alice awg-quick up "$base/alice.conf"
fetch(){ # ip path -> body
 ip netns exec alice python3 - "$1" "$2" <<'PY'
import sys,urllib.request
try:
 print(urllib.request.urlopen("http://%s%s" % (sys.argv[1], sys.argv[2]), timeout=3).read().decode().strip())
except Exception as e:
 print("FAIL", e); sys.exit(1)
PY
}
udp_probe(){ # ip -> body
 ip netns exec alice python3 - "$1" <<'PY'
import socket,sys
s=socket.socket(socket.AF_INET,socket.SOCK_DGRAM); s.settimeout(3)
s.sendto(b"probe",(sys.argv[1],53))
print(s.recv(64).decode().strip())
PY
}
dns_fetch(){ # name -> body via DNS proxy + resolved IP
 ip netns exec alice python3 - "$1" <<'PY'
import socket,struct,sys,urllib.request
name=sys.argv[1]
qid=0x4242
qname=b"".join(bytes([len(p)])+p.encode() for p in name.split("."))+b"\x00"
q=struct.pack("!HHHHHH",qid,0x0100,1,0,0,0)+qname+struct.pack("!HH",1,1)
s=socket.socket(socket.AF_INET,socket.SOCK_DGRAM); s.settimeout(3)
s.sendto(q,("10.77.0.1",53))
resp,_=s.recvfrom(512)
ip=socket.inet_ntoa(resp[-4:])
req=urllib.request.Request("http://%s:8080/" % ip, headers={"Host":name})
print(urllib.request.urlopen(req,timeout=3).read().decode().strip())
PY
}
sleep 1
[ "$(fetch 10.90.0.10:8080 /)" = exit-1 ]
[ "$(fetch 10.90.0.20:8080 /)" = direct ]
[ "$(udp_probe 10.90.0.10)" = exit-1 ]
[ "$(udp_probe 10.90.0.20)" = direct ]
[ "$(dns_fetch direct.example.test)" = direct ]
[ "$(dns_fetch cascade.example.test)" = exit-1 ]
# Fail active exit-1: stop only its responders; local health must fail over to exit-2.
kill "${http_pids[0]}" || true
t0=$(date +%s%3N)
for i in {1..80}; do
 out=$(fetch 10.90.0.10:8080 / 2>/dev/null || true)
 if [ "$out" = exit-2 ]; then break; fi
 sleep .1
done
t1=$(date +%s%3N)
[ "$(fetch 10.90.0.10:8080 /)" = exit-2 ]
[ "$(dns_fetch cascade.example.test)" = exit-2 ]
printf 'AVARI_CASCADE RECOVERY_MS %s\n' "$((t1-t0))" >/dev/ttyAMA0
nodecall cascade/observe observe.json >obs.json
python3 - <<'PY'
import json
o=json.load(open("obs.json"))
assert o["status"]=="active" and o["active_exit"]=="exit-2" and o["last_switch_reason"]=="failover", o
PY
# Restore exit-1; sticky policy must not fail back.
ip netns exec exit1 python3 "$base/responder.py" exit-1 10.90.0.10 >/dev/null 2>&1 &
http_pids[0]=$!
sleep 3
[ "$(fetch 10.90.0.10:8080 /)" = exit-2 ]
nodecall cascade/observe observe.json >obs.json
python3 - <<'PY'
import json
o=json.load(open("obs.json"))
assert o["active_exit"]=="exit-2", o
PY
# Kill exit-2: failover returns to the recovered exit-1 (active sticky exit gone).
kill "${http_pids[1]}" || true
for i in {1..80}; do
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
# Kill exit-1 too: all exits fail -> fail closed for cascade, Direct keeps working.
kill "${http_pids[0]}" || true
for i in {1..80}; do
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
if fetch 10.90.0.10:8080 / 2>/dev/null; then false; fi
[ "$(fetch 10.90.0.20:8080 /)" = direct ]
[ "$(udp_probe 10.90.0.20)" = direct ]
[ "$(dns_fetch direct.example.test)" = direct ]
if dns_fetch cascade.example.test 2>/dev/null; then false; fi
# Restore exit-1 only: cascade recovers; client profile stayed byte-identical.
ip netns exec exit1 python3 "$base/responder.py" exit-1 10.90.0.10 >/dev/null 2>&1 &
http_pids[0]=$!
for i in {1..80}; do
 out=$(fetch 10.90.0.10:8080 / 2>/dev/null || true)
 if [ "$out" = exit-1 ]; then break; fi
 sleep .1
done
[ "$(fetch 10.90.0.10:8080 /)" = exit-1 ]
[ "$(dns_fetch cascade.example.test)" = exit-1 ]
nodecall export profile-only.json >alice.after
cmp alice.before alice.after
# Restart Entry runtime and verify persisted active exit is recovered.
kill -KILL "$rtpid"; wait "$rtpid" 2>/dev/null || true; rtpid=
ip -n server link del avtest
interface
start_runtime
nodecall cascade/observe observe.json >obs.json
python3 - <<'PY'
import json
o=json.load(open("obs.json"))
assert o["status"]=="active" and o["active_exit"]=="exit-1", o
PY
for i in {1..80}; do
 out=$(fetch 10.90.0.10:8080 / 2>/dev/null || true)
 if [ "$out" = exit-1 ]; then break; fi
 sleep .1
done
[ "$(fetch 10.90.0.10:8080 /)" = exit-1 ]
[ "$(fetch 10.90.0.20:8080 /)" = direct ]
printf '\nAVARI_DIRECT CASCADE\n' >/dev/ttyAMA0
