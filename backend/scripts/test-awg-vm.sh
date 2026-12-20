#!/bin/bash
# Run only in a disposable Linux VM with awg, awg-quick and the module installed.
set -euo pipefail
umask 077
[ "${AVARI_DISPOSABLE_VM:-}" = yes ] || exit 2
bin=$(realpath "$1")
suite=${AVARI_VM_BIN:-}
persist=${AVARI_VM_REBOOT:-}
phase=${AVARI_VM_PHASE:-first}
if [ -n "$suite" ];then
 suite=$(realpath "$suite")
 if [ -n "$persist" ];then
 [[ "$persist" =~ ^/root/avari-reboot-[a-zA-Z0-9_-]+$ ]]
 if [ "$phase" = first ];then mkdir -m 700 "$persist";else
 [ "$phase" = resume ]
 [ "$(cat "$persist/boot")" != "$(cat /proc/sys/kernel/random/boot_id)" ]
 fi
 fi
fi
base=$(mktemp -d /run/avari-test.XXXXXXXX)
chmod 711 "$base"
cd "$base"
mkdir state
pid=
http_pid=
node_pid=
cleanup(){
 for child in "$node_pid" "$http_pid";do if [ -n "$child" ];then kill "$child" 2>/dev/null || true;wait "$child" || true;fi;done
 if [ -n "$pid" ];then kill "$pid" 2>/dev/null || true; wait "$pid" || true;fi
 for ns in alice bob server target;do ip netns del "$ns" 2>/dev/null||true;done
 rm -rf "$base"
}
for ns in alice bob server target; do [ ! -e "/run/netns/$ns" ] || exit 2;done
trap cleanup EXIT
for ns in alice bob server target;do ip netns add "$ns";ip -n "$ns" link set lo up;done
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
if [ "$phase" = resume ];then
 cp -a "$persist/state/." state/
 cp "$persist"/{server.conf,server.key,key,bob.conf,updated.conf} .
 pub=$(awg pubkey <server.key)
fi
interface(){
 ip -n server link add avtest type amneziawg
 server awg setconf avtest server.conf
 ip -n server addr add 10.77.0.1/24 dev avtest
 ip -n server link set avtest up
}
interface
start(){
 ip netns exec server "$bin" -owner b -node-uid 65534 -state "$base/state" -vault-key "$base/key" -socket "$base/runtime.sock" -interface avtest -public-key "$pub" -endpoint 192.0.2.100:51820 -pool 10.77.0.0/24 -route 198.51.100.0/24 -awg "$(command -v awg)" &
 pid=$!
 for i in {1..100};do if [ -S runtime.sock ] && kill -0 "$pid";then sleep .15;return;fi;sleep .1;done
 exit 1
}
start
call(){
 setpriv --reuid=65534 --regid=65534 --clear-groups curl -sS --max-time 10 --unix-socket "$base/runtime.sock" -H 'Content-Type: application/json' --data-binary @- "http://runtime/runtime/v1/$1" "${@:2}"
}
profile(){
 printf '{"ID":"%s","OwnerID":"b","Protocol":"awg","Version":%s,"RotatedAt":%s,"Blocked":%s,"Revoked":%s}' "$@"
}
ensure(){
 printf '{"operation_id":"%s","profile":%s}' "$1" "$2"|call ensure -f
}
export_config(){
 printf '%s' "$1"|call export -f|python3 -c 'import json,sys,base64;sys.stdout.buffer.write(base64.b64decode(json.load(sys.stdin)))' >"$2.conf"
}
deny(){
 [ "$(printf '%s' "$1"|call export -o /dev/null -w '%{http_code}')" = 503 ]
}
up(){ ip netns exec "$1" awg-quick up "$base/$2.conf"; }
ok(){ ip netns exec "$1" ping -q -c 3 -i .25 -W 2 10.77.0.1|grep '3 received'; }
offline(){ if ip netns exec "$1" ping -q -c 2 -W 1 10.77.0.1 >/dev/null;then exit 1;fi; }
printf '{}' |call capabilities -f |python3 -c 'import json,sys; assert json.load(sys.stdin)==dict(version=1,protocols=["awg"],export=True)'
[ "$(curl -sS --unix-socket "$base/runtime.sock" -d '{}' http://runtime/runtime/v1/capabilities -o /dev/null -w '%{http_code}')" = 403 ]
if [ -n "$suite" ];then
 ip -n server link add out0 type veth peer name eth0 netns target
 ip -n server addr add 198.51.100.1/24 dev out0
 ip -n server link set out0 up
 ip -n target addr add 198.51.100.2/24 dev eth0
 ip -n target link set eth0 up
 ip -n target route add 10.77.0.0/24 via 198.51.100.1
 server sysctl -qw net.ipv4.ip_forward=1
 ip netns exec target python3 -u - <<'PYHTTP' &
import http.server
class Handler(http.server.BaseHTTPRequestHandler):
 def do_GET(self):
  self.send_response(200)
  self.end_headers()
  self.wfile.write(self.client_address[0].encode())
http.server.HTTPServer(("198.51.100.2",8080), Handler).serve_forever()
PYHTTP
 http_pid=$!
 remote(){ ip netns exec "$1" curl -fsS --noproxy '*' --max-time 3 http://198.51.100.2:8080/; }
 denied(){ if remote alice 2>/dev/null;then echo "unexpected forwarded access";exit 1;fi; }
 if [ "$phase" = resume ];then
  up alice updated
  up bob bob
  denied
  [ "$(ip netns exec alice awg show updated latest-handshakes | awk '{print $2}')" = 0 ]
  [ "$(remote bob)" = 10.77.0.3 ]
  [ "$(server awg show avtest peers|wc -l)" -eq 1 ]
  echo 'VM reboot passed'
  exit 0
 fi
 mkdir exchange
 chown 65534:65534 exchange
 setpriv --reuid=65534 --regid=65534 --clear-groups env AVARI_VM_SOCKET="$base/runtime.sock" AVARI_VM_EXCHANGE="$base/exchange" "$suite/node.test" -test.run '^TestAWGOwnerVM$' -test.v &
 node_pid=$!
 await_profile(){
  for i in {1..250};do
   if [ -f "exchange/$1.conf" ];then
    setpriv --reuid=65534 --regid=65534 --clear-groups cat "exchange/$1.conf" >"$1.conf"
    # Never execute awg-quick hooks from an unprivileged client.
    if grep -Eiv '^(\[Interface\]|\[Peer\]|(PrivateKey|Address|Jc|Jmin|Jmax|S1|S2|H1|H2|H3|H4|PublicKey|Endpoint|AllowedIPs|PersistentKeepalive) = [a-zA-Z0-9+:=/., -]+|)$' "$1.conf" >/dev/null;then exit 1;fi
    return
   fi
   kill -0 "$node_pid" || exit 1
   sleep .1
  done
  exit 1
 }
 await_profile initial
 up alice initial
 [ "$(remote alice)" = 10.77.0.2 ]
 touch exchange/initial.conf.ok
 await_profile updated
 denied
 ip -n alice link del initial
 up alice updated
 [ "$(remote alice)" = 10.77.0.2 ]
 touch exchange/updated.conf.ok
 wait "$node_pid"
 node_pid=
 denied
 b=$(profile bob 1 0 false false)
 ensure create-b "$b"
 export_config "$b" bob
 up bob bob
 [ "$(remote bob)" = 10.77.0.3 ]
 if [ -n "$persist" ];then
  kill -TERM "$pid";wait "$pid";pid=
  cp -a state server.conf server.key key bob.conf updated.conf "$persist/"
  cat /proc/sys/kernel/random/boot_id >"$persist/boot"
 fi
 echo 'HTTPS to AWG forwarded HTTP passed'
 exit 0
fi
a=$(profile alice 1 0 false false)
b=$(profile bob 1 0 false false)
ensure create-a "$a"
ensure create-b "$b"
export_config "$a" alice
export_config "$b" bob
up alice alice
up bob bob
ok alice
ok bob
rotated=$(profile alice 2 2 false false)
ensure rotate-a "$rotated"
deny "$a"
offline alice
echo "old access denied"
ok bob
export_config "$rotated" next
kill -9 "$pid";wait "$pid" || true;pid=
ip -n server link del avtest
interface
start
ensure rotate-a "$rotated"
export_config "$rotated" retry
cmp next.conf retry.conf
ip -n alice link del alice
up alice next
ok alice
begin=$SECONDS
until ip netns exec bob ping -q -c 1 -W 1 10.77.0.1 >/dev/null;do
 if (( SECONDS-begin>=160 ));then echo "bob recovery timeout";exit 1;fi
 sleep 1
done
echo "bob recovery $((SECONDS-begin)) seconds"
ok bob
blocked=$(profile alice 3 2 true false)
ensure block-a "$blocked"
deny "$blocked"
offline alice
unblocked=$(profile alice 4 2 false false)
ensure unblock-a "$unblocked"
ip -n alice link del next
up alice next
ok alice
revoked=$(profile alice 5 2 false true)
ensure delete-a "$revoked"
deny "$revoked"
offline alice
echo "old access denied"
ok bob
[ "$(server awg show avtest peers|wc -l)" -eq 1 ]
kill -TERM "$pid"
wait "$pid"
pid=
start
ip -n alice link del next
up alice next
offline alice
deny "$revoked"
ok bob
echo 'AWG VM lifecycle passed'
