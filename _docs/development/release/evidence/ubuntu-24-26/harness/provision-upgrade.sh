#!/bin/bash
# Disposable Ubuntu cloud VM upgrade/rollback check: 0.1.0-rc.0 -> 0.1.0-rc.1 (schema 7 -> 10).
# Synthetic data only.
set -uo pipefail
SEED=/mnt/seed
. "$SEED/env"
LOG=/root/ubuntu-upgrade.log
CHECKS=/root/checks.tsv
: > "$CHECKS"
exec > >(tee -a "$LOG") 2>&1
upload() {
  local f=$1 n=${2:-$(basename "$1")}
  [ -f "$f" ] || return 0
  curl -fsS --max-time 60 --data-binary "@$f" "http://10.0.2.2:18080/upload/$RUN_ID/$n" >/dev/null 2>&1 || true
}
record() { printf '%s\t%s\n' "$1" "$2" | tee -a "$CHECKS"; upload "$CHECKS" checks.tsv; }
stage() { echo; echo "===== $* ====="; upload "$LOG" progress.log; }
die() { echo "FATAL: $*"; exit 1; }
upload_all() {
  for f in /root/os.txt /root/apt-install.log /root/release.txt /root/rc0-verify.txt \
    /root/fixture.log /root/check-config.log /root/baseline-smoke.log /root/baseline-diagnose.log \
    /root/create.out /root/op-baseline.txt /root/upgrade.log /root/op-after.txt /root/smoke-new.log \
    /root/diagnose-new.log /root/mixed-old.log /root/rollback.log /root/op-rollback.txt \
    /root/smoke-rollback.log /root/schema.txt /root/systemd.txt; do
    [ -f "$f" ] && upload "$f" "$(basename "$f")"
  done
  upload "$CHECKS" checks.tsv
}
finish() {
  local rc=$?
  echo "UPGRADE_PROVISION_EXIT=$rc" >> "$LOG"
  upload_all
  upload "$LOG" final.log
  sync
  systemctl --no-block poweroff >/dev/null 2>&1 || true
}
trap finish EXIT
export DEBIAN_FRONTEND=noninteractive
export PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin
umask 022

stage "wait network"
net_ok=0
for i in $(seq 1 120); do
  if curl -fsS --max-time 3 http://10.0.2.2:18080/health >/dev/null 2>&1; then net_ok=1; break; fi
  sleep 1
done
[ "$net_ok" = 1 ] || die "host upload endpoint unreachable"

stage "OS info and base packages"
{
  date -Is
  cat /etc/os-release
  uname -a
  dpkg --print-architecture
  systemctl --version | head -1
} > /root/os.txt 2>&1
apt-get update > /root/apt-update.log 2>&1
apt-get install -y --no-install-recommends nftables iproute2 util-linux coreutils wireguard-tools age curl openssl ca-certificates python3 iputils-ping jq lsb-release kmod sqlite3 > /root/apt-install.log 2>&1
echo "apt_install_rc=$?" | tee -a /root/apt-install.log
[ "${PIPESTATUS[0]}" = 0 ] || true

stage "fetch rc1 bundle, verify, extract; verify rc0 bundle"
BUNDLE_NAME="avari-${REL}-linux-${ARCH}.tar.gz"
mkdir -p /root/release
rc1_ok=0
if curl -fsSL --retry 3 --max-time 300 -o "/root/release/$BUNDLE_NAME" "http://10.0.2.2:18080/assets/$BUNDLE_NAME"; then
  echo "$EXPECTED_SHA  /root/release/$BUNDLE_NAME" | sha256sum -c - && rc1_ok=1
fi
mkdir -p /opt/avari-release/bundle-new /opt/avari-release/bundle-old
tar -xzf "/root/release/$BUNDLE_NAME" -C /opt/avari-release/bundle-new
( cd /opt/avari-release/bundle-new && sha256sum -c SHA256SUMS ) || rc1_ok=0
curl -fsSL --retry 3 --max-time 300 -o "/root/release/rc0-${ARCH}.tar.gz" "http://10.0.2.2:18080/assets/rc0-${ARCH}.tar.gz"
echo "$RC0_SHA  /root/release/rc0-${ARCH}.tar.gz" | sha256sum -c - > /root/rc0-verify.txt 2>&1
rc0_dl=$?
tar -xzf "/root/release/rc0-${ARCH}.tar.gz" -C /opt/avari-release/bundle-old > /root/rc0-verify.txt 2>&1 || true
( cd /opt/avari-release/bundle-old && sha256sum -c SHA256SUMS ) >> /root/rc0-verify.txt 2>&1
rc0_ok=$?
{
  echo "rc1_sha_ok=$rc1_ok"
  echo "expected_rc1_sha=$EXPECTED_SHA"
  sha256sum "/root/release/$BUNDLE_NAME" 2>&1 || true
  echo "rc0_sha_rc=$rc0_ok"
  cat /root/rc0-verify.txt
  sha256sum /opt/avari-release/bundle-old/avari-node /opt/avari-release/bundle-new/avari-node
} > /root/release.txt 2>&1
cat /root/release.txt
[ "$rc1_ok" = 1 ] && [ "$rc0_ok" = 0 ] || die "bundle verification failed"

stage "install release scripts and fixtures"
install -d -m 0755 /usr/local/libexec/avari/scripts/release /usr/local/libexec/avari/packaging/release /usr/local/libexec/avari/packaging/systemd /opt/avari-release/scripts/release /opt/avari-release/packaging
cp -a "$SEED"/scripts/release/*.sh /opt/avari-release/scripts/release/
cp -a "$SEED"/packaging/. /opt/avari-release/packaging/
cp -a "$SEED"/scripts/release/. /usr/local/libexec/avari/scripts/release/
cp -a "$SEED"/packaging/. /usr/local/libexec/avari/
chmod 0755 /usr/local/libexec/avari/scripts/release/*.sh /opt/avari-release/scripts/release/*.sh
for u in avari-node avari-runtime avari-collector avari-probe; do
  id -u "$u" >/dev/null 2>&1 || useradd --system --user-group --no-create-home --shell /usr/sbin/nologin "$u"
done
install -d -m 700 /root/service-lab
install -m 700 "$SEED/replay" /root/service-lab/replay
install -m 700 /opt/avari-release/bundle-old/avari-membership /root/service-lab/avari-membership
( cd /root/service-lab && AVARI_SERVICE_FIXTURE=yes ./replay -test.run '^TestServiceFixture$' ) > /root/fixture.log 2>&1
fix_rc=$?
echo "fixture_rc=$fix_rc" >> /root/fixture.log
[ "$fix_rc" = 0 ] || die "fixture failed"
cat /root/fixture.log
cp /root/service-lab/create.json /root/create.json
install -d -m 750 -g avari-node /etc/avari-node
for f in node.json node.key node.crt result.key ca.crt operator.crt; do
  install -m 640 -g avari-node "/root/service-lab/$f" "/etc/avari-node/$f"
done

baseline_smoke() {
  local out=$1 rc=0 code
  {
    for p in live ready ready/runtime; do
      code=$(curl -sS -o /dev/null -w '%{http_code}' --max-time 5 --cacert /root/service-lab/ca.crt --cert /root/service-lab/operator.crt --key /root/service-lab/operator.key "https://localhost:28443/$p" 2>&1) || true
      echo "$p=$code"; [ "$code" = 204 ] || rc=1
    done
    for p in healthz readyz; do
      code=$(curl -sS -o /dev/null -w '%{http_code}' --max-time 5 "http://127.0.0.1:8091/$p" 2>&1) || true
      echo "collector_$p=$code"; [ "$code" = 204 ] || rc=1
    done
    code=$(curl -sS -o /dev/null -w '%{http_code}' --max-time 5 -H "Authorization: Bearer $(cat /etc/avari-collector/api-token)" http://127.0.0.1:8091/api/v1/monitoring/status 2>&1) || true
    echo "collector_status=$code"; [ "$code" = 200 ] || rc=1
  } > "$out" 2>&1
  echo "baseline_smoke_rc=$rc" >> "$out"
  return $rc
}
stage "baseline rc0 deployment"
sh /opt/avari-release/scripts/release/deploy.sh --version 0.1.0-rc.0 --bundle /opt/avari-release/bundle-old --no-systemd > /root/deploy-old.log 2>&1
echo "deploy_rc0_rc=$?" | tee -a /root/deploy-old.log
install -m 0755 /opt/avari-release/packaging/systemd/check-legacy /usr/local/libexec/avari/check-legacy
install -m 0755 /opt/avari-release/packaging/systemd/maintenance /usr/local/libexec/avari/maintenance
install -d -m 700 /etc/avari-runtime
head -c 32 /dev/urandom > /etc/avari-runtime/key
chmod 600 /etc/avari-runtime/key
printf 'AVARI_RUNTIME_ARGS="-owner b -node-uid %s -observer-uid 65533 -mieru-listen 127.0.0.1:24445 -mieru-endpoint 127.0.0.1:24445 -mieru-allow 127.0.0.1/32"\n' "$(id -u avari-node)" > /etc/avari-runtime/runtime.env
chmod 600 /etc/avari-runtime/runtime.env
install -d -m 750 -g avari-collector /etc/avari-collector
install -d -m 750 -g avari-probe /etc/avari-probe
token=$(openssl rand -hex 24); api=$(openssl rand -hex 24)
printf '%s' "$token" > /etc/avari-probe/token
printf '%s' "$api" > /etc/avari-collector/api-token
printf '{"probe-local-1":"%s"}\n' "$token" > /etc/avari-collector/probe-tokens.json
printf 'AVARI_COLLECTOR_ARGS="-listen 127.0.0.1:8091 -db /var/lib/avari-collector/collector.db -probe-tokens-file /etc/avari-collector/probe-tokens.json -api-token-file /etc/avari-collector/api-token -retention 1h -stale-after 2m -gap-after 4m -alert-threshold 3"\n' > /etc/avari-collector/collector.env
printf 'AVARI_PROBE_ARGS="-id probe-local-1 -node-id node-a -point local -collector-url http://127.0.0.1:8091 -token-file /etc/avari-probe/token -check-url http://127.0.0.1:8091/healthz -interval 2s -queue 10"\n' > /etc/avari-probe/probe.env
chmod 640 /etc/avari-collector/collector.env /etc/avari-probe/probe.env
chown root:avari-collector /etc/avari-collector/collector.env
chown root:avari-probe /etc/avari-probe/probe.env
chown avari-collector:avari-collector /etc/avari-collector/probe-tokens.json /etc/avari-collector/api-token
chown avari-probe:avari-probe /etc/avari-probe/token
chmod 600 /etc/avari-collector/probe-tokens.json /etc/avari-collector/api-token /etc/avari-probe/token
unset token api
sh /opt/avari-release/scripts/release/check-config.sh --node-config /etc/avari-node/node.json --runtime-env /etc/avari-runtime/runtime.env --collector-env /etc/avari-collector/collector.env --probe-env /etc/avari-probe/probe.env > /root/check-config.log 2>&1
echo "check_config_rc=$?" >> /root/check-config.log
systemctl mask avari-server-gate.service >/dev/null 2>&1 || true
systemctl daemon-reload
systemctl enable --now avari-runtime.service avari-node.service avari-collector.service avari-probe.service > /root/systemd.txt 2>&1
echo "enable_rc0_rc=$?" >> /root/systemd.txt
wait_node() {
  for i in $(seq 1 150); do
    code=$(curl -sS -o /dev/null -w '%{http_code}' --max-time 5 --cacert /root/service-lab/ca.crt --cert /root/service-lab/operator.crt --key /root/service-lab/operator.key https://localhost:28443/ready 2>/dev/null || true)
    [ "$code" = 204 ] && return 0
    sleep 0.5
  done
  return 1
}
wait_node || { echo "rc0 node not ready"; systemctl --no-pager --full status avari-node.service avari-runtime.service; journalctl -u avari-node.service -u avari-runtime.service -n 80 --no-pager; die "rc0 not ready"; }
baseline_smoke /root/baseline-smoke.log
bs_rc=$?
sh /opt/avari-release/scripts/release/diagnose.sh --node-url https://localhost:28443 --collector-url http://127.0.0.1:8091 --api-token-file /etc/avari-collector/api-token > /root/baseline-diagnose.log 2>&1
bd_rc=$?; echo "baseline_diagnose_rc=$bd_rc" >> /root/baseline-diagnose.log
schema() { python3 - "$1" <<'PY'
import sqlite3,sys
print(sqlite3.connect(sys.argv[1]).execute("PRAGMA user_version").fetchone()[0])
PY
}
oldschema=$(schema /var/lib/avari-node/operations.db)
{
  echo "schema_old=$oldschema"
  echo "baseline_smoke_rc=$bs_rc"
  echo "baseline_diagnose_rc=$bd_rc"
  grep '^current=' /root/baseline-diagnose.log || true
} > /root/schema.txt
cat /root/schema.txt
curl -fsS --cacert /root/service-lab/ca.crt --cert /root/service-lab/operator.crt --key /root/service-lab/operator.key -H 'Content-Type: application/json' --data-binary @/root/create.json https://localhost:28443/api/v1/profiles > /root/create.out 2>&1
echo "create_rc=$?" >> /root/create.out
curl -fsS --cacert /root/service-lab/ca.crt --cert /root/service-lab/operator.crt --key /root/service-lab/operator.key https://localhost:28443/api/v1/operations/op > /root/op-baseline.txt 2>&1
echo >> /root/op-baseline.txt
[ "$oldschema" = 7 ] && [ "$bs_rc" = 0 ] && [ "$bd_rc" = 0 ] && grep -q AcceptedLocally /root/op-baseline.txt && record rc0_baseline_schema7 PASS || record rc0_baseline_schema7 FAIL

stage "stop services, pre-upgrade consistent backup, upgrade rc0 -> rc1"
systemctl stop avari-node.service avari-runtime.service avari-collector.service avari-probe.service
python3 - <<'PY'
import sqlite3
src=sqlite3.connect('/var/lib/avari-node/operations.db')
dst=sqlite3.connect('/root/rc0-operations.db')
src.backup(dst); dst.close(); src.close()
PY
sh /opt/avari-release/scripts/release/upgrade.sh --from 0.1.0-rc.0 --to 0.1.0-rc.1 --bundle /opt/avari-release/bundle-new --activate > /root/upgrade.log 2>&1
up_rc=$?
echo "upgrade_rc=$up_rc" >> /root/upgrade.log
cat /root/upgrade.log
if [ "$up_rc" = 0 ]; then record upgrade_activate PASS; else record upgrade_activate FAIL; fi
wait_node || { echo "rc1 node not ready"; systemctl --no-pager --full status avari-node.service avari-runtime.service; journalctl -u avari-node.service -u avari-runtime.service -n 80 --no-pager; }
newschema=$(schema /var/lib/avari-node/operations.db)
python3 - "$newschema" > /root/schema.txt 2>&1 <<'PY'
import sqlite3,sys
print("schema_new="+sys.argv[1])
c=sqlite3.connect('/var/lib/avari-node/operations.db')
tables={r[0] for r in c.execute("SELECT name FROM sqlite_master WHERE type='table'")}
print("profile_metadata="+str('profile_metadata' in tables))
print("billing_payments="+str('billing_payments' in tables))
print("op_rows="+str(c.execute("SELECT count(*) FROM operations WHERE operation_id='op'").fetchone()[0]))
PY
curl -sS --cacert /root/service-lab/ca.crt --cert /root/service-lab/operator.crt --key /root/service-lab/operator.key https://localhost:28443/api/v1/operations/op > /root/op-after.txt 2>&1
echo >> /root/op-after.txt
sh /opt/avari-release/scripts/release/smoke.sh --node-url https://localhost:28443 --ca /root/service-lab/ca.crt --cert /root/service-lab/operator.crt --key /root/service-lab/operator.key --collector-url http://127.0.0.1:8091 --api-token-file /etc/avari-collector/api-token > /root/smoke-new.log 2>&1
sn_rc=$?; echo "smoke_new_rc=$sn_rc" >> /root/smoke-new.log
sh /opt/avari-release/scripts/release/diagnose.sh --node-url https://localhost:28443 --collector-url http://127.0.0.1:8091 --api-token-file /etc/avari-collector/api-token > /root/diagnose-new.log 2>&1
dn_rc=$?; echo "diagnose_new_rc=$dn_rc" >> /root/diagnose-new.log
cat /root/schema.txt
grep '^current=' /root/diagnose-new.log || true
cat /root/op-after.txt
if [ "$newschema" = 10 ] && grep -q 'profile_metadata=True' /root/schema.txt && grep -q 'billing_payments=True' /root/schema.txt && grep -q '"operation_id":"op"' /root/op-after.txt && [ "$sn_rc" = 0 ] && [ "$dn_rc" = 0 ] && grep -q 'current=releases/0.1.0-rc.1' /root/diagnose-new.log; then
  record rc1_upgrade_schema10 PASS
else
  record rc1_upgrade_schema10 FAIL
fi

stage "mixed-version: old Node must reject migrated v10 database"
mkdir -p /tmp/mixed
chmod 700 /tmp/mixed
python3 - <<'PY'
import json
c=json.load(open('/etc/avari-node/node.json'))
c['DataDir']='/tmp/mixed'
c['HTTPS']='127.0.0.1:29443'
c['GRPC']='127.0.0.1:29444'
c['Socket']='/tmp/mixed/runtime.sock'
open('/tmp/mixed/node.json','w').write(json.dumps(c))
import sqlite3
src=sqlite3.connect('/var/lib/avari-node/operations.db')
dst=sqlite3.connect('/tmp/mixed/operations.db')
src.backup(dst); dst.close(); src.close()
PY
mrc=0
timeout 5 /usr/local/libexec/avari/releases/0.1.0-rc.0/avari-node -config /tmp/mixed/node.json > /root/mixed-old.log 2>&1 || mrc=$?
echo "mixed_rc=$mrc" >> /root/mixed-old.log
cat /root/mixed-old.log
if [ "$mrc" != 0 ] && grep -q 'unsupported database version 10' /root/mixed-old.log; then record mixed_version_rejected PASS; else record mixed_version_rejected FAIL; fi

stage "rollback rc1 -> rc0 with consistent DB restore"
systemctl stop avari-node.service avari-runtime.service avari-collector.service avari-probe.service
sh /opt/avari-release/scripts/release/rollback.sh --from 0.1.0-rc.1 --to 0.1.0-rc.0 --no-systemd > /root/rollback.log 2>&1
rb_rc=$?
echo "rollback_rc=$rb_rc" >> /root/rollback.log
rm -f /var/lib/avari-node/operations.db /var/lib/avari-node/operations.db-wal /var/lib/avari-node/operations.db-shm
cp /root/rc0-operations.db /var/lib/avari-node/operations.db
chown avari-node:avari-node /var/lib/avari-node/operations.db
chmod 600 /var/lib/avari-node/operations.db
systemctl start avari-runtime.service avari-node.service avari-collector.service avari-probe.service
wait_node || { echo "rc0 rollback node not ready"; systemctl --no-pager --full status avari-node.service avari-runtime.service; journalctl -u avari-node.service -u avari-runtime.service -n 80 --no-pager; }
rbschema=$(schema /var/lib/avari-node/operations.db)
curl -sS --cacert /root/service-lab/ca.crt --cert /root/service-lab/operator.crt --key /root/service-lab/operator.key https://localhost:28443/api/v1/operations/op > /root/op-rollback.txt 2>&1
echo >> /root/op-rollback.txt
baseline_smoke /root/smoke-rollback.log
sr_rc=$?
cat /root/op-rollback.txt
{
  echo "schema_rollback=$rbschema"
  echo "rollback_rc=$rb_rc"
  echo "smoke_rollback_rc=$sr_rc"
  readlink /usr/local/libexec/avari/current || true
} >> /root/schema.txt
if [ "$rbschema" = 7 ] && [ "$rb_rc" = 0 ] && [ "$sr_rc" = 0 ] && grep -q '"operation_id":"op"' /root/op-rollback.txt; then
  record rc0_rollback_schema7 PASS
else
  record rc0_rollback_schema7 FAIL
fi
stage "final state"
for u in avari-runtime.service avari-node.service avari-collector.service avari-probe.service; do
  echo "$u active=$(systemctl is-active "$u" 2>&1) enabled=$(systemctl is-enabled "$u" 2>&1)"
done >> /root/systemd.txt
upload_all
echo "AVARI_UBUNTU_UPGRADE_DONE"
