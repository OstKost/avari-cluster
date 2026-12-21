#!/bin/bash
set -Eeuo pipefail
[[ $(cat /var/lib/cloud/data/instance-id) =~ ^avari-[a-f0-9]{32}$ && $(uname -m) == aarch64 && -c /dev/ttyAMA0 ]] || exit 1
systemctl mask --runtime --now serial-getty@ttyAMA0.service
umask 077
exec >/run/avari-upgrade.log 2>&1
finish(){
 trap - EXIT
 if [ "$1" != 0 ]; then tail -100 /run/avari-upgrade.log >/dev/ttyAMA0 || true; printf '\nAVARI_DIRECT FAILED %d\n' "$2" >/dev/ttyAMA0; fi
 systemctl --no-block poweroff
}
trap 'finish "$?" "${failed:-$LINENO}"' EXIT
trap 'failed=$LINENO' ERR
mkdir /run/lab-seed
mount -t iso9660 -o ro,nosuid,nodev,noexec /dev/disk/by-label/cidata /run/lab-seed
mkdir -p /opt/avari-release
cp -a /run/lab-seed/scripts /run/lab-seed/packaging /opt/avari-release/
cp -a /run/lab-seed/bundle-old /run/lab-seed/bundle-new /opt/avari-release/
for b in bundle-old bundle-new; do
 if [[ -f /opt/avari-release/$b/sha256sums && ! -f /opt/avari-release/$b/SHA256SUMS ]]; then
  mv /opt/avari-release/$b/sha256sums /opt/avari-release/$b/SHA256SUMS
 fi
done
for u in avari-node avari-runtime avari-collector avari-probe; do
 id -u "$u" >/dev/null 2>&1 || useradd --system --user-group --no-create-home --shell /usr/sbin/nologin "$u"
done
install -d -m 700 /root/service-lab
install -m 700 /opt/avari-release/bundle-old/replay /root/service-lab/replay
install -m 700 /opt/avari-release/bundle-old/avari-membership /root/service-lab/avari-membership
(
 cd /root/service-lab
 AVARI_SERVICE_FIXTURE=yes ./replay -test.run '^TestServiceFixture$'
 install -d -m 750 -g avari-node /etc/avari-node
 install -m 640 -g avari-node node.json node.key node.crt result.key ca.crt operator.crt /etc/avari-node/
)
sh /opt/avari-release/scripts/release/deploy.sh --version 0.1.0-rc.0 --bundle /opt/avari-release/bundle-old --no-systemd
install -m 755 /opt/avari-release/packaging/systemd/check-legacy /usr/local/libexec/avari/check-legacy
install -m 755 /opt/avari-release/packaging/systemd/maintenance /usr/local/libexec/avari/maintenance
install -d -m 700 /etc/avari-runtime
head -c 32 /dev/urandom >/etc/avari-runtime/key
echo 'AVARI_RUNTIME_ARGS="-owner b -node-uid '"$(id -u avari-node)"' -observer-uid 65533 -mieru-listen 127.0.0.1:24445 -mieru-endpoint 127.0.0.1:24445 -mieru-allow 127.0.0.1/32"' >/etc/avari-runtime/runtime.env
install -d -m 750 -g avari-collector /etc/avari-collector
install -d -m 750 -g avari-probe /etc/avari-probe
token=$(openssl rand -hex 24)
api=$(openssl rand -hex 24)
printf '%s' "$token" >/etc/avari-probe/token
printf '%s' "$api" >/etc/avari-collector/api-token
printf '{"probe-local-1":"%s"}\n' "$token" >/etc/avari-collector/probe-tokens.json
echo 'AVARI_COLLECTOR_ARGS="-listen 127.0.0.1:8091 -db /var/lib/avari-collector/collector.db -probe-tokens-file /etc/avari-collector/probe-tokens.json -api-token-file /etc/avari-collector/api-token -retention 1h -stale-after 2m -gap-after 4m -alert-threshold 3"' >/etc/avari-collector/collector.env
echo 'AVARI_PROBE_ARGS="-id probe-local-1 -node-id node-a -point local -collector-url http://127.0.0.1:8091 -token-file /etc/avari-probe/token -check-url http://127.0.0.1:8091/healthz -interval 2s -queue 10"' >/etc/avari-probe/probe.env
chmod 640 /etc/avari-collector/collector.env /etc/avari-probe/probe.env
chown root:avari-collector /etc/avari-collector/collector.env
chown root:avari-probe /etc/avari-probe/probe.env
chown avari-collector:avari-collector /etc/avari-collector/probe-tokens.json /etc/avari-collector/api-token
chown avari-probe:avari-probe /etc/avari-probe/token
chmod 600 /etc/avari-collector/probe-tokens.json /etc/avari-collector/api-token /etc/avari-probe/token
sh /opt/avari-release/scripts/release/check-config.sh \
 --node-config /etc/avari-node/node.json \
 --runtime-env /etc/avari-runtime/runtime.env \
 --collector-env /etc/avari-collector/collector.env \
 --probe-env /etc/avari-probe/probe.env
systemctl mask avari-server-gate.service
systemctl daemon-reload
systemctl enable --now avari-runtime.service avari-node.service avari-collector.service avari-probe.service
wait_node(){
 for i in {1..150}; do
  if curl -fsS --cacert /root/service-lab/ca.crt --cert /root/service-lab/operator.crt --key /root/service-lab/operator.key https://localhost:28443/ready >/dev/null 2>&1; then return 0; fi
  sleep .2
 done
 return 1
}
if ! wait_node; then
 systemctl --no-pager --full status avari-node.service avari-runtime.service >/dev/ttyAMA0 || true
 journalctl -u avari-node.service -u avari-runtime.service -n 80 --no-pager >/dev/ttyAMA0 || true
 exit 1
fi
node_smoke_baseline(){
 for p in live ready ready/runtime; do
  code=$(curl -sS -o /dev/null -w '%{http_code}' --max-time 5 \
   --cacert /root/service-lab/ca.crt --cert /root/service-lab/operator.crt --key /root/service-lab/operator.key \
   "https://localhost:28443/$p")
  [[ $code == 204 ]]
 done
 for p in healthz readyz; do
  code=$(curl -sS -o /dev/null -w '%{http_code}' --max-time 5 "http://127.0.0.1:8091/$p")
  [[ $code == 204 ]]
 done
 code=$(curl -sS -o /dev/null -w '%{http_code}' --max-time 5 -H "Authorization: Bearer $(cat /etc/avari-collector/api-token)" http://127.0.0.1:8091/api/v1/monitoring/status)
 [[ $code == 200 ]]
}
node_smoke_baseline
schema(){ python3 - "$1" <<'PY'
import sqlite3,sys
print(sqlite3.connect(sys.argv[1]).execute("PRAGMA user_version").fetchone()[0])
PY
}
oldschema=$(schema /var/lib/avari-node/operations.db)
printf 'AVARI_UPGRADE SCHEMA_OLD %s\n' "$oldschema" >/dev/ttyAMA0
[[ $oldschema == 7 ]]
# Create a real operation through the baseline Node API.
curl -fsS --cacert /root/service-lab/ca.crt --cert /root/service-lab/operator.crt --key /root/service-lab/operator.key \
 -H 'Content-Type: application/json' --data-binary @/root/service-lab/create.json \
 https://localhost:28443/api/v1/profiles >/run/create.out
curl -fsS --cacert /root/service-lab/ca.crt --cert /root/service-lab/operator.crt --key /root/service-lab/operator.key \
 https://localhost:28443/api/v1/operations/op | grep -q 'AcceptedLocally'
# Stop services and take a consistent pre-upgrade DB backup for rollback recovery.
systemctl stop avari-node.service avari-runtime.service avari-collector.service avari-probe.service
python3 - <<'PY'
import sqlite3
src=sqlite3.connect('/var/lib/avari-node/operations.db')
dst=sqlite3.connect('/root/rc0-operations.db')
src.backup(dst)
dst.close(); src.close()
PY
# Upgrade to current release and migrate schema 7 -> 10.
sh /opt/avari-release/scripts/release/upgrade.sh --from 0.1.0-rc.0 --to 0.1.0-rc.1 --bundle /opt/avari-release/bundle-new --activate
wait_node
newschema=$(schema /var/lib/avari-node/operations.db)
printf 'AVARI_UPGRADE SCHEMA_NEW %s\n' "$newschema" >/dev/ttyAMA0
if [[ $newschema != 10 ]]; then
 {
  ls -l /usr/local/libexec/avari/current /usr/local/libexec/avari/avari-node
  sha256sum /usr/local/libexec/avari/current/avari-node
  systemctl --no-pager --full status avari-node.service || true
  journalctl -u avari-node.service -n 80 --no-pager || true
  ps -ef | grep avari-node | grep -v grep || true
 } >/dev/ttyAMA0 2>&1
 exit 1
fi
python3 - <<'PY'
import sqlite3
c=sqlite3.connect('/var/lib/avari-node/operations.db')
tables={r[0] for r in c.execute("SELECT name FROM sqlite_master WHERE type='table'")}
assert 'profile_metadata' in tables, tables
assert 'billing_payments' in tables, tables
assert c.execute("SELECT count(*) FROM operations WHERE operation_id='op'").fetchone()[0]==1
PY
opresp=$(curl -sS -w ' HTTP:%{http_code}' --cacert /root/service-lab/ca.crt --cert /root/service-lab/operator.crt --key /root/service-lab/operator.key \
 https://localhost:28443/api/v1/operations/op || true)
printf 'AVARI_UPGRADE OP_AFTER %s\n' "$opresp" >/dev/ttyAMA0
echo "$opresp" | grep -qE 'AcceptedLocally|Applied'
echo "$opresp" | grep -q '"operation_id":"op"'
sh /opt/avari-release/scripts/release/smoke.sh \
 --node-url https://localhost:28443 \
 --ca /root/service-lab/ca.crt --cert /root/service-lab/operator.crt --key /root/service-lab/operator.key \
 --collector-url http://127.0.0.1:8091 --api-token-file /etc/avari-collector/api-token
sh /opt/avari-release/scripts/release/diagnose.sh \
 --node-url https://localhost:28443 --collector-url http://127.0.0.1:8091 \
 --api-token-file /etc/avari-collector/api-token >/run/diagnose-new.log
grep -q 'current=releases/0.1.0-rc.1' /run/diagnose-new.log
# Mixed-version check: old Node must refuse the migrated v10 database.
mkdir -p /tmp/mixed
python3 - <<'PY'
import json
c=json.load(open('/etc/avari-node/node.json'))
c['DataDir']='/tmp/mixed'
c['HTTPS']='127.0.0.1:29443'
c['GRPC']='127.0.0.1:29444'
c['Socket']='/tmp/mixed/runtime.sock'
open('/tmp/mixed/node.json','w').write(json.dumps(c))
PY
python3 - <<'PY'
import sqlite3
src=sqlite3.connect('/var/lib/avari-node/operations.db')
dst=sqlite3.connect('/tmp/mixed/operations.db')
src.backup(dst)
dst.close(); src.close()
PY
rc=0
timeout 5 /usr/local/libexec/avari/releases/0.1.0-rc.0/avari-node -config /tmp/mixed/node.json >/run/mixed-old.log 2>&1 || rc=$?
cat /run/mixed-old.log >/dev/ttyAMA0 || true
[[ $rc != 0 ]]
grep -q 'unsupported database version 10' /run/mixed-old.log
printf 'AVARI_UPGRADE MIXED_REJECTED\n' >/dev/ttyAMA0
# Rollback: switch release, then restore the consistent baseline DB backup.
systemctl stop avari-node.service avari-runtime.service avari-collector.service avari-probe.service
sh /opt/avari-release/scripts/release/rollback.sh --from 0.1.0-rc.1 --to 0.1.0-rc.0 --no-systemd
rm -f /var/lib/avari-node/operations.db-wal /var/lib/avari-node/operations.db-shm
cp /root/rc0-operations.db /var/lib/avari-node/operations.db
systemctl start avari-runtime.service avari-node.service avari-collector.service avari-probe.service
wait_node
rollbackschema=$(schema /var/lib/avari-node/operations.db)
printf 'AVARI_UPGRADE SCHEMA_ROLLBACK %s\n' "$rollbackschema" >/dev/ttyAMA0
[[ $rollbackschema == 7 ]]
oprollback=$(curl -sS --cacert /root/service-lab/ca.crt --cert /root/service-lab/operator.crt --key /root/service-lab/operator.key \
 https://localhost:28443/api/v1/operations/op || true)
printf 'AVARI_UPGRADE OP_ROLLBACK %s\n' "$oprollback" >/dev/ttyAMA0
echo "$oprollback" | grep -qE 'AcceptedLocally|Applied'
echo "$oprollback" | grep -q '"operation_id":"op"'
node_smoke_baseline
printf 'AVARI_UPGRADE ROLLBACK_RESTORED\n' >/dev/ttyAMA0
printf '\nAVARI_DIRECT UPGRADE\n' >/dev/ttyAMA0
