# Sourced only by direct.sh inside its disposable reboot guest.
[[ ${BASH_SOURCE[0]} == /run/lab-seed/service.sh && -f /run/lab-seed/reboot &&
   $(cat /var/lib/cloud/data/instance-id) =~ ^avari-[a-f0-9]{32}$ &&
   $(uname -m) == aarch64 && -c /dev/ttyAMA0 ]] || exit 1
trap 'failed=$((4000+LINENO))' ERR
node_check(){
 python3 -I - "$1" <<'PY' || { failed=$((5000+$?)); exit 1; }
import http.client,json,os,ssl,sys,time
os.chdir("/root/service-lab")
ctx=ssl.create_default_context(cafile="ca.crt")
ctx.load_cert_chain("operator.crt","operator.key")
def request(method,path,body=None):
 c=http.client.HTTPSConnection("localhost",28443,context=ctx,timeout=2)
 try:
  c.request(method,path,body,{"Content-Type":"application/json"})
  r=c.getresponse()
  return r.status,r.read()
 finally:
  c.close()
revoke=sys.argv[1]=="revoke"
phase=sys.argv[1]
op={"revoke":"del","lost":"lost","fresh":"fresh"}.get(phase,"op")
for i in range(100):
 try:
  status,data=request("GET","/api/v1/operations/"+op)
  if status==200 and json.loads(data)["status"]=="Applied":
   break
  if status==404 and revoke:
   status,_=request("DELETE","/api/v1/profiles/p",open("revoke.json","rb").read())
   if status!=202:
    sys.exit(200)
  if status==404 and phase in ("create","lost","fresh"):
   if phase=="fresh":
    denied,_=request("POST","/api/v1/profiles",open("lost.json","rb").read())
    if denied!=403:
     sys.exit(201)
   status,_=request("POST","/api/v1/profiles",open(phase+".json","rb").read())
   if status!=202:
    sys.exit(status%100+100)
 except ConnectionRefusedError:
  pass
 time.sleep(.1)
else:
 sys.exit(90 if "status" not in globals() else status%100+10)
PY
}
probe(){
 (
  cd /var/lib/avari-test-client
  AVARI_SERVICE_CONNECTION="$1" setpriv --reuid=avari-node --regid=avari-node --clear-groups --no-new-privs "$lib/probe" -test.run '^TestServiceConnection$' -test.v -test.timeout 20s >probe.log 2>&1
  grep -q '^--- PASS: TestServiceConnection ' probe.log
 )
}
legacy=avari-server-gate.service
unit=avari-runtime.service
lib=/usr/local/libexec/avari
if [[ ! -d /root/avari-reboot ]]; then
 install -D -m 755 /run/lab-seed/runtime "$lib/avari-runtime"
 useradd --system --user-group --no-create-home --shell /usr/sbin/nologin avari-node
 install -d -m 700 -o avari-node /var/lib/avari-test-client
 install -m 755 /run/lab-seed/service-replay "$lib/probe"
 install -m 644 /run/lab-seed/node.service /etc/systemd/system/avari-node.service
 install -m 700 /run/lab-seed/service-avari-backup "$lib/avari-backup"
 install -m 755 /run/lab-seed/service-avari-node "$lib/avari-node"
 install -d -m 700 /root/service-lab
 (
  cd /root/service-lab
  install -m 700 /run/lab-seed/service-avari-membership avari-membership
  install -m 700 /run/lab-seed/service-replay replay
  AVARI_SERVICE_FIXTURE=yes ./replay -test.run '^TestServiceFixture$'
  install -d -m 750 -g avari-node /etc/avari-node
  install -m 640 -g avari-node node.json node.key node.crt result.key ca.crt operator.crt /etc/avari-node/
 )
 install -m 755 /run/lab-seed/maintenance "$lib/maintenance"
 install -m 755 /run/lab-seed/check-legacy "$lib/check-legacy"
 install -m 644 /run/lab-seed/runtime.service "/etc/systemd/system/$unit"
 install -d -m 700 /etc/avari-runtime
 head -c 32 /dev/urandom >/etc/avari-runtime/key
 echo 'AVARI_RUNTIME_ARGS="-owner b -node-uid '"$(id -u avari-node)"'  -observer-uid 65533 -mieru-listen 127.0.0.1:24445 -mieru-endpoint 127.0.0.1:24445 -mieru-allow 127.0.0.1/32"' >/etc/avari-runtime/runtime.env
 # A harmless process stands in for the standalone writer.
 cat >"/run/systemd/system/$legacy" <<'UNIT'
[Service]
ExecStart=/usr/bin/sleep infinity
Restart=always
UNIT
 systemctl daemon-reload
 systemctl start "$unit"
 [[ $(systemctl show "$unit" -p ActiveState --value) == inactive ]]
 systemctl start "$legacy"
 systemctl start "$unit"
 [[ $(systemctl show "$unit" -p ActiveState --value) == inactive ]]
 systemctl is-active --quiet "$legacy"
 systemctl mask "$legacy"
 systemctl start "$unit"
 [[ $(systemctl show "$unit" -p ActiveState --value) == inactive ]]
 systemctl is-active --quiet "$legacy"
 systemctl stop "$legacy"
 systemctl enable --now "$unit" avari-node.service
 systemctl is-active --quiet avari-node.service
else
 [[ -d /var/lib/avari-runtime/node-paused ]]
 [[ $(systemctl show avari-node.service -p ActiveState --value) == inactive ]]
fi
systemctl is-active --quiet "$unit"
if systemctl start "$legacy"; then exit 1; fi
for i in {1..100}; do
 if [[ -S /run/avari-runtime/runtime.sock.read && -S /run/avari-runtime/runtime.sock ]]; then break; fi
 sleep .1
done
setpriv --reuid=65533 --regid=65533 --clear-groups python3 -I - <<'PY'
import http.client,json,socket
c=http.client.HTTPConnection("localhost")
c.sock=socket.socket(socket.AF_UNIX)
c.sock.settimeout(4)
c.sock.connect("/run/avari-runtime/runtime.sock.read")
c.request("POST","/runtime/v1/capabilities","{}")
r=c.getresponse()
if r.status!=200 or json.load(r)["protocols"]!=["mieru"]:
 raise RuntimeError("runtime not ready")
PY
count_status(){
 setpriv --reuid=avari-node --regid=avari-node --clear-groups python3 -I - "$1" <<'PY'
import http.client,socket,sys
c=http.client.HTTPConnection("localhost")
c.sock=socket.socket(socket.AF_UNIX)
c.sock.settimeout(4)
c.sock.connect("/run/avari-runtime/runtime.sock")
c.request("POST","/runtime/v1/profile-count","{}")
r=c.getresponse()
if r.status!=int(sys.argv[1]) or r.read().strip()!=(b"1" if r.status==200 else b""):
 raise RuntimeError("unexpected inventory response")
PY
}
if [[ ! -d /root/avari-reboot ]]; then node_check create; probe save; fi
count_status 200
# An inactive adapter's database must prevent a false clean inventory.
orphan=/var/lib/avari-runtime/hy2.db
[[ ! -e $orphan ]]
printf synthetic >"$orphan"
count_status 503
[[ $(cat "$orphan") == synthetic ]]
rm "$orphan"
count_status 200
"$lib/maintenance" pause
[[ $(systemctl show avari-node.service -p ActiveState --value) == inactive ]]
systemctl start "$unit"
[[ $(systemctl show "$unit" -p ActiveState --value) == inactive ]]
[[ ! -S /run/avari-runtime/runtime.sock ]]
if [[ ! -d /root/avari-reboot ]]; then
 # Disposable guest only. Compare every database with the just-stopped
 # source before substituting the staged copy. No newer events exist.
 lab=/root/service-lab
 digest=$("$lib/avari-backup" -mode create -owner b -archive "$lab/owner.age" -recipient "$(cat "$lab/recipient")")
 "$lib/avari-backup" -mode stage -owner b -archive "$lab/owner.age" -identity "$lab/recovery.key" -sha256 "$digest" -dest "$lab/stage"
 printf '%s' "$digest" >"$lab/digest"
 "$lib/avari-backup" -mode compare-current -owner b -dest "$lab/stage"
 for pair in node runtime; do
  src=/var/lib/avari-$pair
  dst=$lab/stage/$pair
  for file in "$src"/*.db "$src"/*.db-wal "$src"/node.id; do
   if [[ -f $file && ${file##*/} != sessions.db && ${file##*/} != sessions.db-wal ]]; then
    cmp "$file" "$dst/${file##*/}"
   fi
  done
  [[ ! -e $dst/key ]]
  mv "$src" "$lab/original-$pair"
  mv "$dst" "$src"
 done
 chown -R avari-node:avari-node /var/lib/avari-node
fi
"$lib/maintenance" release-after-verification
[[ $(systemctl show "$unit" -p ActiveState --value) == inactive ]]
systemctl start "$unit"
for i in {1..100}; do
 [[ -S /run/avari-runtime/runtime.sock ]] && break
 sleep .1
done
[[ -S /run/avari-runtime/runtime.sock ]]
systemctl start avari-node.service
[[ $(systemctl show avari-node.service -p ActiveState --value) == inactive ]]
chmod 000 /run/avari-runtime/runtime.sock
if "$lib/maintenance" resume-node; then exit 1; fi
[[ -d /var/lib/avari-runtime/node-paused ]]
chmod 600 /run/avari-runtime/runtime.sock
"$lib/maintenance" resume-node
systemctl is-active --quiet avari-node.service
node_check restored
probe restored
if [[ -d /root/avari-reboot ]]; then
 node_check revoke
 probe revoked
 node_check lost
 probe lost
fi
systemctl stop "$unit"
# A manual writer can outlive the service. Hold the same directory lock
# via a separate open file description while the helper runs.
(
 exec 7</var/lib/avari-runtime
 flock -n 7
 if "$lib/maintenance" pause; then exit 1; fi
 [[ -d /var/lib/avari-runtime/maintenance ]]
 if "$lib/maintenance" release-after-verification; then exit 1; fi
 [[ -d /var/lib/avari-runtime/maintenance ]]
)
if [[ -d /root/avari-reboot ]]; then
 # The live Owner has now confirmed revoke v2. The authentic v1 archive
 # must stay quarantined even though its digest and identity still match.
 lab=/root/service-lab
 "$lib/avari-backup" -mode stage -owner b -archive "$lab/owner.age" -identity "$lab/recovery.key" -sha256 "$(cat "$lab/digest")" -dest "$lab/stale"
 if "$lib/avari-backup" -mode compare-current -owner b -dest "$lab/stale"; then exit 1; fi
 [[ -d $lab/stale/runtime/maintenance/quarantine && -d $lab/stale/node/quarantine ]]
 if rmdir "$lab/stale/runtime/maintenance"; then exit 1; fi
fi
"$lib/maintenance" release-after-verification
if [[ -d /root/avari-reboot ]]; then
 # Model external fencing and loss. Replacement gets no old state or key.
 for unit_name in avari-node.service avari-runtime.service; do
  [[ $(systemctl show "$unit_name" -p ActiveState --value) == inactive ]]
 done
 for pair in node runtime; do
  mv "/var/lib/avari-$pair" "$lab/lost-$pair"
  mv "/etc/avari-$pair" "$lab/lost-config-$pair"
 done
 (
  cd "$lab"
  AVARI_SERVICE_FIXTURE=yes AVARI_LOST_OWNER=yes ./replay -test.run '^TestServiceFixture$'
  install -d -m 750 -g avari-node /etc/avari-node
  install -m 640 -g avari-node replacement.json /etc/avari-node/node.json
  install -m 640 -g avari-node replacement.key replacement.crt new-result.key ca.crt operator.crt /etc/avari-node/
 )
 install -d -m 700 /etc/avari-runtime
 head -c 32 /dev/urandom >/etc/avari-runtime/key
 echo 'AVARI_RUNTIME_ARGS="-owner c -node-uid '"$(id -u avari-node)"' -observer-uid 65533 -mieru-listen 127.0.0.1:24445 -mieru-endpoint 127.0.0.1:24445 -mieru-allow 127.0.0.1/32"' >/etc/avari-runtime/runtime.env
 systemctl reset-failed avari-node.service avari-runtime.service
 systemctl start avari-runtime.service avari-node.service
 node_check fresh
 probe fresh
 probe retired
 systemctl stop avari-node.service avari-runtime.service
fi
# Immediate resume-node right after starting runtime must wait for socket and
# capabilities readiness instead of failing with runtime unavailable.
"$lib/maintenance" pause
"$lib/maintenance" release-after-verification
systemctl start "$unit"
"$lib/maintenance" resume-node
systemctl is-active --quiet avari-node.service
systemctl stop avari-node.service "$unit"
trap 'failed=$LINENO' ERR
