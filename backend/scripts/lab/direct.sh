#!/bin/bash
set -Eeuo pipefail
[[ $(cat /var/lib/cloud/data/instance-id) =~ ^avari-[a-f0-9]{32}$ && $(uname -m) == aarch64 && -c /dev/ttyAMA0 ]] || exit 1
systemctl mask --runtime --now serial-getty@ttyAMA0.service
umask 077
exec >/run/avari-direct.log 2>&1
finish(){
 trap - EXIT
 if [ "$1" != 0 ]; then printf '\nAVARI_DIRECT FAILED %d\n' "$2" >/dev/ttyAMA0; fi
 systemctl --no-block poweroff
}
trap 'finish "$?" "${failed:-$LINENO}"' EXIT
trap 'failed=$LINENO' ERR
mkdir /run/lab-seed
mount -t iso9660 -o ro,nosuid,nodev,noexec /dev/disk/by-label/cidata /run/lab-seed
if [[ -f /run/lab-seed/reboot ]]; then source /run/lab-seed/service.sh; fi
bin=/root/runtime
install -m 700 /run/lab-seed/runtime "$bin"
base=$(mktemp -d /run/avari-test.XXXXXXXX)
chmod 711 "$base"
cd "$base"
mkdir state
pid=
http_pid=
tls_pid=
echo_pid=
cleanup(){
 for child in "$tls_pid" "$http_pid" "$echo_pid";do if [ -n "$child" ];then kill "$child" 2>/dev/null || true;wait "$child" || true;fi;done
 if [ -n "$pid" ];then kill "$pid" 2>/dev/null || true; wait "$pid" || true;fi
 for ns in alice bob server;do ip netns del "$ns" 2>/dev/null||true;done
 rm -rf "$base"
}
for ns in alice bob server; do [ ! -e "/run/netns/$ns" ] || exit 2;done
trap 'rc=$?; line=${failed:-$LINENO}; cleanup; finish "$rc" "$line"' EXIT
for ns in alice bob server;do ip netns add "$ns";ip -n "$ns" link set lo up;done
server(){ ip netns exec server "$@"; }
for pair in alice:1 bob:2;do
 ns=${pair%:*}; n=${pair#*:}
 ip -n server link add "s$n" type veth peer name eth0 netns "$ns"
 ip -n server addr add "192.0.$n.1/24" dev "s$n"
 ip -n server link set "s$n" up
 ip -n "$ns" addr add "192.0.$n.2/24" dev eth0
 ip -n "$ns" link set eth0 up
 ip -n "$ns" route add 192.0.2.100/32 via "192.0.$n.1"
done
ip -n server addr add 192.0.2.100/32 dev lo
persist=/root/avari-reboot
resume=false
if [[ -f /run/lab-seed/reboot && -d $persist ]]; then
 resume=true
 [[ $(cat "$persist/boot") != "$(cat /proc/sys/kernel/random/boot_id)" ]]
 cp -a "$persist/state/." state/
 cp "$persist"/{key,alice.conf,bob.conf,server.conf,server.key} .
 pub=$(awg pubkey <server.key)
else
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
fi
interface(){
 ip -n server link add avtest type amneziawg
 server awg setconf avtest server.conf
 ip -n server addr add 10.77.0.1/24 dev avtest
 ip -n server link set avtest up
}
interface
runtime_args=(-observer-uid 65533 -owner b -node-uid 65534 -vault-key "$base/key" -interface avtest -public-key "$pub"
 -endpoint 192.0.2.100:51820 -pool 10.77.0.0/24 -awg "$(command -v awg)")
combined=no
replay_prefix=()
if [[ -f /run/lab-seed/vless-client ]]; then
 combined=vless
 replay_prefix=(ip netns exec alice)
 install -D -m 755 /run/lab-seed/vless-client /usr/local/libexec/avari-lab/xray
 head -c 32 /dev/urandom >identity
 openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -nodes -days 1 \
  -subj /CN=synthetic.example.test -keyout tls.key -out cert.pem
 ip netns exec server openssl s_server -accept 127.0.0.1:24449 -cert cert.pem -key tls.key -alpn h2,http/1.1 -www -quiet &
 tls_pid=$!
 runtime_args+=(-vless-listen 192.0.2.100:24448 -vless-endpoint 192.0.2.100:24448 -vless-allow 10.77.0.1/32
  -vless-target 127.0.0.1:24449 -vless-sni synthetic.example.test -vless-key "$base/identity" -vless-short-id "$(openssl rand -hex 8)")
elif [[ -f /run/lab-seed/mieru-cluster ]]; then
 combined=mieru
 replay_prefix=(ip netns exec alice)
 runtime_args+=(-mieru-listen 192.0.2.100:24444 -mieru-endpoint 192.0.2.100:24444 -mieru-allow 10.77.0.1/32)
elif [[ -f /run/lab-seed/combined ]]; then
 combined=yes
 replay_prefix=(ip netns exec alice)
 openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -nodes -days 1 \
  -subj /CN=hy2.test -addext subjectAltName=DNS:hy2.test -keyout tls.key -out cert.pem
 chmod 644 cert.pem
 runtime_args+=(-hy2-listen 192.0.2.100:24443 -hy2-endpoint 192.0.2.100:24443 -hy2-name hy2.test
  -hy2-allow 10.77.0.1/32 -hy2-cert "$base/cert.pem" -hy2-key "$base/tls.key")
fi
start(){
 ip netns exec server "$bin" "${runtime_args[@]}" -state "$base/state" -socket "$base/runtime.sock" &
 pid=$!
 # SIGKILL leaves a stale socket. Require a live response as the Node UID.
 for i in {1..100}; do
  kill -0 "$pid" || return 1
  if [[ -S runtime.sock ]] && call ready probe 1; then return; fi
  sleep .1
 done
 return 1
}
observer(){
 setpriv --reuid=65533 --regid=65533 --clear-groups --no-new-privs python3 -I - <<'PYOBS'
import http.client,json,socket
with socket.socket(socket.AF_UNIX) as s:
 try:
  s.connect("runtime.sock")
 except PermissionError:
  pass
 else:
  raise RuntimeError("operator reached writer")
c=http.client.HTTPConnection("localhost",timeout=8)
c.sock=socket.socket(socket.AF_UNIX)
c.sock.settimeout(8)
c.sock.connect("runtime.sock.read")
def request(action,body,status):
 c.request("POST","/runtime/v1/"+action,json.dumps(body),{"Content-Type":"application/json"})
 r=c.getresponse()
 data=r.read()
 if r.status!=status or (status==403 and data):
  raise RuntimeError("unexpected operator response")
 if status==200:
  return json.loads(data)
caps=request("capabilities",{},200)
if caps["export"] is not False or "awg" not in caps["protocols"]:
 raise RuntimeError("invalid observer capabilities")
query={"profile_id":"alice"}
profile=request("observe",query,200)
if profile!=dict(ID="alice",OwnerID="b",Protocol="awg",Version=1,Revoked=False):
 raise RuntimeError("unexpected metadata")
request("export",profile,403)
request("ensure",dict(operation_id="operator",profile=dict(profile,Version=2,Revoked=True)),403)
if request("observe",query,200)!=profile:
 raise RuntimeError("operator changed state")
PYOBS
}
fence(){
 observer
 # The second writer shares only the interface and network namespace.
 mkdir -p contender
 local rc=0
 timeout 5 ip netns exec server "$bin" "${runtime_args[@]}" -state "$base/contender" -socket "$base/second.sock" >contender.log 2>&1 || rc=$?
 [[ $rc == 1 && ! -e second.sock && ! -e contender/runtime.db ]]
 grep -q 'AWG interface writer unavailable$' contender.log
 # Check manual launches too, independently of the systemd guard.
 mkdir contender/maintenance
 rc=0
 timeout 4 ip netns exec server "$bin" -owner b -node-uid 65534 -vault-key "$base/key" \
  -mieru-listen 127.0.0.1:24445 -mieru-endpoint 127.0.0.1:24445 -mieru-allow 127.0.0.1/32 \
  -state "$base/contender" -socket "$base/second.sock" >contender.log 2>&1 || rc=$?
 [[ $rc == 1 && ! -e second.sock && ! -e contender/mieru.db ]]
 grep -q 'runtime state writer unavailable$' contender.log
 rmdir contender/maintenance
 # A different protocol has neither the AWG interface lock nor its DB lock.
 for resource in socket state; do
  local dir=contender path=second.sock
  if [[ $resource == socket ]]; then path=runtime.sock; else dir=state; fi
  # In the combined Mieru scenario the primary writer already owns
  # state/mieru.db. Require its inode to survive, or continued absence.
  local before=absent
  if [[ -e $dir/mieru.db ]]; then before=$(stat -c %d:%i "$dir/mieru.db"); fi
  rc=0
  timeout 4 ip netns exec server "$bin" -owner b -node-uid 65534 -vault-key "$base/key" \
   -mieru-listen 127.0.0.1:24445 -mieru-endpoint 127.0.0.1:24445 -mieru-allow 127.0.0.1/32 \
   -state "$base/$dir" -socket "$base/$path" >contender.log 2>&1 || rc=$?
  [[ $rc == 1 && ! -e second.sock ]]
  if [[ $before == absent ]]; then
   [[ ! -e $dir/mieru.db ]]
  else
   [[ $(stat -c %d:%i "$dir/mieru.db") == "$before" ]]
  fi
  grep -q "runtime $resource writer unavailable$" contender.log
  call ready probe 1
 done
}
call(){
 setpriv --reuid=65534 --regid=65534 --clear-groups python3 - "$base/runtime.sock" "$@" <<'PY'
import base64,http.client,json,socket,sys
path,action,name,version=sys.argv[1:]
p=dict(ID=name,OwnerID="b",Protocol="awg",Version=int(version),Revoked=version=="3")
if version in ("2","3"): p["RotatedAt"]=2
c=http.client.HTTPConnection("localhost",timeout=8)
c.sock=socket.socket(socket.AF_UNIX)
c.sock.settimeout(8)
c.sock.connect(path)
if action=="ready":
 c.request("POST","/runtime/v1/capabilities","{}",{"Content-Type":"application/json"})
 r=c.getresponse()
 sys.exit(0 if r.status==200 and "awg" in json.load(r)["protocols"] else 1)
method="ensure" if action=="ensure" else "export"
data=dict(operation_id=name+version,profile=p) if method=="ensure" else p
c.request("POST","/runtime/v1/"+method,json.dumps(data),{"Content-Type":"application/json"})
r=c.getresponse()
if r.status!={"ensure":204,"export":200,"deny":503}[action]: raise RuntimeError("runtime response")
if action=="export": sys.stdout.buffer.write(base64.b64decode(json.load(r)))
PY
}
start
for ns in alice bob;do
 if ! $resume; then
  call ensure "$ns" 1
  call ensure "$ns" 1
  call export "$ns" 1 >"$ns.conf"
 fi
 ip netns exec "$ns" awg-quick up "$base/$ns.conf"
done
mkdir /run/lab-seed-empty
server python3 -m http.server 8080 --bind 10.77.0.1 --directory /run/lab-seed-empty &
http_pid=$!
fetch(){
 ip netns exec "$1" python3 -c 'import urllib.request;assert urllib.request.urlopen("http://10.77.0.1:8080/",timeout=3).status==200'
}
sleep 1
if ! $resume; then
fetch alice
fetch bob
fence
fetch alice
fetch bob
kill -KILL "$pid"
rc=0
wait "$pid" || rc=$?
[[ $rc == 137 ]]
pid=
ip -n server link del avtest
interface
start
fence
call export alice 1 >again
cmp alice.conf again
ip -n alice link del alice
ip -n bob link del bob
for ns in alice bob; do ip netns exec "$ns" awg-quick up "$base/$ns.conf"; done
fetch alice
call ensure alice 2
call deny alice 1
if fetch alice;then false;fi
fetch bob
call export alice 2 >rotated
if cmp -s alice.conf rotated;then false;fi
call ensure alice 2
call export alice 2 >again
cmp rotated again
ip -n alice link del alice
mv rotated alice.conf
ip netns exec alice awg-quick up "$base/alice.conf"
fetch alice
[[ $(server awg show avtest peers | wc -l) == 2 ]]
call ensure alice 3
else
 call export bob 1 >again
 cmp bob.conf again
fi
call deny alice 1
call deny alice 2
call deny alice 3
if fetch alice;then false;fi
fetch bob
[[ $(server awg show avtest peers | wc -l) == 1 ]]
if [[ -f /run/lab-seed/replay ]]; then
 if [[ $combined == mieru || $combined == vless ]]; then
  ip netns exec server setpriv --reuid=65534 --regid=65534 --clear-groups python3 -I -c '
import socketserver
class Echo(socketserver.BaseRequestHandler):
    def handle(self):
        while data := self.request.recv(1024):
            self.request.sendall(data)
socketserver.ThreadingTCPServer(("10.77.0.1",8081), Echo).serve_forever()' &
  echo_pid=$!
 fi
 labbin=/usr/local/libexec/avari-lab
 install -d -m 755 "$labbin"
 for exe in replay avari-node avari-membership; do install -m 755 "/run/lab-seed/$exe" "$labbin/$exe"; done
 install -d -o 65534 -g 65534 -m 700 exchange
 AVARI_COMBINED="$combined" AVARI_AWG_VM="$base" "${replay_prefix[@]}" setpriv --reuid=65534 --regid=65534 --clear-groups "$labbin/replay" -test.run '^TestDistributedReplay$' -test.timeout 100s >test.log 2>&1 &
 replay_pid=$!
 for n in 1 2; do
  for i in {1..600}; do
   [[ -f exchange/$n ]] && break
   if ! kill -0 "$replay_pid" 2>/dev/null; then
    failed=$(sed -nE 's/.*process_test.go:([0-9]+).*/9\1/p' test.log | head -1)
    if [[ -z "$failed" ]]; then
     wait "$replay_pid" || failed=$((8000+$?))
    fi
    exit 1
   fi
   sleep .1
  done
  [[ -f exchange/$n ]]
  if [[ $combined != no ]]; then
   if [[ $combined == mieru || $combined == vless ]]; then
    setpriv --reuid=65534 --regid=65534 --clear-groups grep -qx "$combined" "exchange/$n"
   fi
   fetch bob
   [[ $(server awg show avtest peers | wc -l) == 1 ]]
   setpriv --reuid=65534 --regid=65534 --clear-groups touch "exchange/$n.ok"
   continue
  fi
  if [[ $n == 2 ]] && fetch alice; then false; fi
  ip -n alice link del alice
  # Only import the key from the unprivileged process. Never execute its hooks.
  setpriv --reuid=65534 --regid=65534 --clear-groups cat "exchange/$n" | python3 -c '
import base64,pathlib,sys
template=pathlib.Path("bob.conf").read_text().splitlines()
lines=sys.stdin.buffer.read(8192).decode().splitlines()
key=lines[1].removeprefix("PrivateKey = ")
if len(base64.b64decode(key,validate=True))!=32 or lines[2]!="Address = 10.77.0.4/32": sys.exit(1)
template[1:3]=["PrivateKey = "+key,lines[2]]
if lines!=template: sys.exit(1)
print("\n".join(template))' >alice.conf
  ip netns exec alice awg-quick up "$base/alice.conf"
  fetch alice
  fetch bob
  [[ $(server awg show avtest peers | wc -l) == 2 ]]
  setpriv --reuid=65534 --regid=65534 --clear-groups touch "exchange/$n.ok"
 done
 wait "$replay_pid"
 if fetch alice; then false; fi
 fetch bob
 [[ $(server awg show avtest peers | wc -l) == 1 ]]
 if [[ $combined == vless ]]; then
  printf '\nAVARI_DIRECT VLESS_CLUSTER\n' >/dev/ttyAMA0
 elif [[ $combined == mieru ]]; then
  printf '\nAVARI_DIRECT MIERU_CLUSTER\n' >/dev/ttyAMA0
 elif [[ $combined == yes ]]; then
  printf '\nAVARI_DIRECT COMBINED\n' >/dev/ttyAMA0
 else
  printf '\nAVARI_DIRECT CLUSTER\n' >/dev/ttyAMA0
 fi
 exit 0
fi
if $resume; then
 printf '\nAVARI_DIRECT RESTORED\n' >/dev/ttyAMA0
elif [[ -f /run/lab-seed/reboot ]]; then
 kill "$pid"
 wait "$pid"
 pid=
 mkdir "$persist"
 cp -a state key server.conf server.key alice.conf bob.conf "$persist/"
 cat /proc/sys/kernel/random/boot_id >"$persist/boot"
 install -m 700 "$0" /var/lib/cloud/scripts/per-boot/avari-direct
 systemctl mask systemd-networkd-wait-online.service
 sync
 printf '\nAVARI_DIRECT SAVED\n' >/dev/ttyAMA0
else
 printf '\nAVARI_DIRECT OK\n' >/dev/ttyAMA0
fi
