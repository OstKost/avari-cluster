#!/bin/bash
# Provision only a fresh disposable Debian VM. No changes to the host.
set -euo pipefail
umask 077
[[ ${AVARI_DISPOSABLE_VM:-} == yes && $EUID == 0 && $(systemd-detect-virt --vm) != none ]] || exit 2
fixture=/var/lib/avari-vm-test
phase=${1:-first}
bin=$(pwd)
if [[ $phase == first ]]; then
 for path in "$fixture" /etc/avari-{runtime,node} /var/lib/avari-{runtime,node} /etc/amnezia/amneziawg/avari0.conf /etc/systemd/system/avari-{runtime,node}.service /usr/local/libexec/avari-{runtime,node};do
  [[ ! -e $path ]] || { echo "existing path $path";exit 2; }
 done
 useradd --system --user-group --no-create-home --shell /usr/sbin/nologin avari-node
 install -d -m 755 /usr/local/libexec
 install -m 755 avari-node avari-runtime /usr/local/libexec/
 install -m 644 avari-{node,runtime}.service /etc/systemd/system/
 install -d -m 700 /etc/avari-runtime "$fixture"
 install -d -m 750 -g avari-node /etc/avari-node
 mkdir -p /etc/amnezia/amneziawg
 head -c 32 /dev/urandom >/etc/avari-runtime/key
 awg genkey > "$fixture/server.key"
 cat >/etc/amnezia/amneziawg/avari0.conf <<CONF
[Interface]
PrivateKey = $(cat "$fixture/server.key")
Address = 10.77.0.1/24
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
CONF
 cat >/etc/avari-runtime/runtime.env <<ENV
OWNER=b
PUBLIC_KEY=$(awg pubkey < "$fixture/server.key")
ENDPOINT=192.0.2.1:51820
POOL=10.77.0.0/24
ROUTE=
NODE_UID=$(id -u avari-node)
ENV
 systemctl daemon-reload
 systemd-analyze verify avari-node.service avari-runtime.service
 systemctl enable avari-runtime avari-node
 systemctl start avari-runtime
 exchange=$(mktemp -d /run/avari-fixture.XXXXXXXX)
 chown nobody:nogroup "$exchange"
 setpriv --reuid=65534 --regid=65534 --clear-groups env AVARI_VM_BIN="$bin" AVARI_VM_EXCHANGE="$exchange" ./node.test -test.run '^TestSystemdOwnerVM$' -test.v &
 pid=$!
 for i in {1..100};do [[ ! -e $exchange/prepared ]] || break; kill -0 "$pid";sleep .1;done
 for file in node.json 1.crt 2.crt 4.crt b.key b.sign;do
  install -m 640 -g avari-node "$exchange/$file" "/etc/avari-node/$file"
 done
 systemctl start avari-node
 wait "$pid"
 for file in port operator.key p.conf q.conf remove.json;do install -m 600 "$exchange/$file" "$fixture/$file";done
 rm -rf "$exchange"
 cat /proc/sys/kernel/random/boot_id >"$fixture/boot"
else
 [[ $phase == resume && $(cat /proc/sys/kernel/random/boot_id) != "$(cat "$fixture/boot")" ]]
fi
cd "$fixture"
port=$(cat port)
api(){
 local path=$1;shift
 curl -sS --max-time 4 --noproxy '*' --resolve "localhost:$port:127.0.0.1" --cacert /etc/avari-node/1.crt --cert /etc/avari-node/2.crt --key operator.key "https://localhost:$port/$path" "$@"
}
ready(){
 for i in {1..40};do
  if [[ $(api ready/runtime -o /dev/null -w '%{http_code}') == 204 ]];then return;fi
  sleep .5
 done
 exit 1
}
ready
systemctl is-active avari-node avari-runtime awg-quick@avari0
node_pid=$(systemctl show avari-node -p MainPID --value)
grep -Eq '^CapEff:[[:space:]]+0+$' "/proc/$node_pid/status"
grep -Eq '^NoNewPrivs:[[:space:]]+1$' "/proc/$node_pid/status"
[[ $(stat -c %U /var/lib/avari-node/operations.db) == avari-node ]]
[[ $(stat -c %U /var/lib/avari-runtime/runtime.db) == root ]]
for path in /etc/avari-runtime/key /var/lib/avari-runtime/runtime.db;do
 if runuser -u avari-node -- test -r "$path";then exit 1;fi
 if runuser -u avari-node -- test -w "$path";then exit 1;fi
done
[[ $(stat -c %a /var/lib/avari-node) == 700 ]]
[[ $(stat -c %a /var/lib/avari-runtime) == 700 ]]
[[ $(stat -c %a /run/avari-runtime/runtime.sock) == 600 ]]
for op in op other;do api api/v1/operations/$op -f |grep -q Applied;done
ip netns add avclient
ip link add avserver type veth peer name eth0 netns avclient
ip addr add 192.0.2.1/24 dev avserver
ip link set avserver up
ip -n avclient addr add 192.0.2.2/24 dev eth0
ip -n avclient link set eth0 up
client(){ ip netns exec avclient "$@"; }
connect(){
 grep -Eiv '^(\[Interface\]|\[Peer\]|(PrivateKey|Address|Jc|Jmin|Jmax|S1|S2|H1|H2|H3|H4|PublicKey|Endpoint|AllowedIPs|PersistentKeepalive) = [a-zA-Z0-9+:=/., -]+|)$' "$1.conf" >/dev/null && exit 1
 client awg-quick up "$fixture/$1.conf"
}
ping_server(){ client ping -q -c 3 -i .25 -W 1 10.77.0.1|grep '3 received'; }
connect p
if [[ $phase == first ]];then
 ping_server
 systemctl stop avari-runtime
 [[ $(api ready -o /dev/null -w '%{http_code}') == 204 ]]
 [[ $(api ready/runtime -o /dev/null -w '%{http_code}') == 503 ]]
 [[ $(api api/v1/profiles/p -X DELETE -H 'Content-Type: application/json' --data-binary @remove.json -o /dev/null -w '%{http_code}') == 202 ]]
 for i in {1..40};do if api api/v1/operations/removed -f|grep -q Applying;then break;fi;sleep .25;done
 api api/v1/operations/removed -f |grep -q Applying
 systemctl restart avari-node
 systemctl start avari-runtime
 ready
 for i in {1..40};do if api api/v1/operations/removed -f|grep -q Applied;then break;fi;sleep .25;done
fi
api api/v1/operations/removed -f |grep -q Applied
api admin/v1/confirmed/b/p -f|grep -q '"Revoked":true'
api admin/v1/confirmed/b/q -f|grep -q '"Revoked":false'
[[ $(awg show avari0 peers|wc -l) == 1 ]]
if client ping -q -c 2 -W 1 10.77.0.1 >/dev/null;then exit 1;fi
if [[ $phase == resume ]];then [[ $(client awg show p latest-handshakes|awk '{print $2}') == 0 ]];fi
ip -n avclient link del p
connect q
ping_server
if [[ $phase == resume ]];then
 # A second database and socket must not bypass the per-interface lock.
 (
  source /etc/avari-runtime/runtime.env
  mkdir -m 700 competitor
  trap 'rm -rf competitor' EXIT
  if timeout 4 /usr/local/libexec/avari-runtime -interface avari0 -owner "$OWNER" -public-key "$PUBLIC_KEY" -endpoint "$ENDPOINT" -pool "$POOL" -node-uid "$NODE_UID" -state "$fixture/competitor" -socket "$fixture/competitor/runtime.sock" 2>competitor/result;then exit 1;fi
  grep -q 'AWG interface writer unavailable' competitor/result
  [[ ! -e competitor/runtime.db ]]
 )
 # This is an intentional crash of the disposable test service.
 old_pid=$(systemctl show avari-runtime -p MainPID --value)
 systemctl kill --kill-whom=main --signal=KILL avari-runtime
 for i in {1..50};do
  current=$(systemctl show avari-runtime -p MainPID --value)
  if [[ $current != 0 && $current != "$old_pid" ]];then break;fi
  sleep .2
 done
 [[ $current != 0 && $current != "$old_pid" ]]
 [[ $(systemctl show avari-node -p MainPID --value) == "$node_pid" ]]
 ready
 [[ $(api api/v1/profiles/p -X DELETE -H 'Content-Type: application/json' --data-binary @remove.json -o /dev/null -w '%{http_code}') == 202 ]]
 api api/v1/operations/removed -f |grep -q Applied
 api admin/v1/confirmed/b/p -f|grep -q '"Version":2'
 [[ $(awg show avari0 peers|wc -l) == 1 ]]
 ping_server
 # Recreating the underlying interface must repopulate only active peers.
 systemctl restart awg-quick@avari0
 ready
 [[ $(systemctl show avari-runtime -p MainPID --value) != "$current" ]]
 [[ $(systemctl show avari-node -p MainPID --value) == "$node_pid" ]]
 [[ $(awg show avari0 peers|wc -l) == 1 ]]
 ip -n avclient link del q
 connect p
 if client ping -q -c 2 -W 1 10.77.0.1 >/dev/null;then exit 1;fi
 [[ $(client awg show p latest-handshakes|awk '{print $2}') == 0 ]]
 ip -n avclient link del p
 connect q
 ping_server
fi
python3 - <<'PYLOG'
import base64, pathlib, subprocess
logs=subprocess.check_output(["journalctl","-u","avari-node","-u","avari-runtime","-o","cat"])
for name in ["p.conf","q.conf"]:
 data=pathlib.Path(name).read_bytes()
 key=data.split(b"PrivateKey = ")[1].splitlines()[0]
 if any(value in logs for value in (key,base64.b64decode(key),base64.b64encode(data))):
  raise SystemExit("test credential in service logs")
PYLOG
ip netns del avclient
echo "systemd VM $phase passed"
