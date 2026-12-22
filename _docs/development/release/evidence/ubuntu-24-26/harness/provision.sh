#!/bin/bash
# Disposable Ubuntu cloud VM compatibility check for Avari Cluster 0.1.0-rc.1.
# Only synthetic data; never prints secrets/tokens.
set -uo pipefail
SEED=/mnt/seed
# shellcheck disable=SC1091
. "$SEED/env"
LOG=/root/ubuntu-check.log
CHECKS=/root/checks.tsv
: > "$CHECKS"
exec > >(tee -a "$LOG") 2>&1

upload() {
  local f=$1 n=${2:-$(basename "$1")}
  [ -f "$f" ] || return 0
  curl -fsS --max-time 60 --data-binary "@$f" "http://10.0.2.2:18080/upload/$RUN_ID/$n" >/dev/null 2>&1 || true
}
record() {
  printf '%s\t%s\n' "$1" "$2" | tee -a "$CHECKS"
  upload "$CHECKS" checks.tsv
}
stage() {
  echo
  echo "===== $* ====="
  upload "$LOG" progress.log
}
die() { echo "FATAL: $*"; exit 1; }
upload_all() {
  for f in /root/os.txt /root/os-after.txt /root/apt-update.log /root/github-net.txt \
    /root/pkg-policy.txt /root/pkg-versions.txt /root/apt-search-amnezia.txt /root/apt-install.log \
    /root/capabilities.txt /root/awg-env.txt /root/awg-deps.log /root/awg-download.log \
    /root/awg-module-build.log /root/awg-tools-build.log /root/awg-link.txt /root/awg-verify.txt /root/awg-runtime-test.log \
    /root/release-download.txt /root/bundle-sha.txt /root/fixture.log \
    /root/check-config.log /root/check-config-badperm.log /root/check-config-badsecret.log \
    /root/deploy.log /root/mask-legacy.log /root/smoke.log /root/diagnose.log \
    /root/smoke-after.log /root/diagnose-after.log /root/probe-status.json /root/systemd.txt \
    /root/journal.txt /root/perms.txt /root/listeners.txt /root/mtls.txt \
    /root/runtime-caps-mieru.json /root/runtime-caps-hy2.json /root/runtime-caps-vless.json /root/runtime-caps-awg.json \
    /root/runtime-perm.txt /root/protocols.txt /root/updater-verify.log /root/updater-check.log \
    /root/updater-negative.log /root/updater-service.txt /root/updater-apply.log \
    /root/updater-state.json /root/service-units-verify.log; do
    [ -f "$f" ] && upload "$f" "$(basename "$f")"
  done
  upload "$CHECKS" checks.tsv
}
finish() {
  local rc=$?
  echo "PROVISION_EXIT=$rc" >> "$LOG"
  upload_all
  upload "$LOG" final.log
  sync
  systemctl --no-block poweroff >/dev/null 2>&1 || true
}
trap finish EXIT

export DEBIAN_FRONTEND=noninteractive
export PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin
umask 022

stage "wait network and host upload endpoint"
net_ok=0
for i in $(seq 1 120); do
  if curl -fsS --max-time 3 http://10.0.2.2:18080/health >/dev/null 2>&1; then net_ok=1; break; fi
  sleep 1
done
echo "host_health=$net_ok"
[ "$net_ok" = 1 ] || die "host upload endpoint unreachable"
curl -sS -I --max-time 20 https://github.com/OstKost/avari-cluster/releases/download/v0.1.0-rc.1/release-manifest.json > /root/github-net.txt 2>&1
echo "github_head_rc=$?" >> /root/github-net.txt

stage "OS and environment"
{
  echo "date=$(date -Is)"
  cat /etc/os-release
  echo "--- lsb_release ---"
  lsb_release -a 2>&1 || true
  echo "--- uname ---"
  uname -a
  echo "kernel=$(uname -r)"
  echo "arch=$(uname -m)"
  echo "dpkg_arch=$(dpkg --print-architecture)"
  echo "--- systemd ---"
  systemctl --version | head -2
  echo "--- resources ---"
  nproc
  free -m
  df -h /
  echo "--- cmdline ---"
  cat /proc/cmdline
} > /root/os.txt 2>&1
cat /root/os.txt

stage "APT update and package availability"
apt-get update > /root/apt-update.log 2>&1
echo "apt_update_rc=$?" | tee -a /root/apt-update.log
apt-cache policy nftables iproute2 util-linux coreutils wireguard-tools age curl openssl ca-certificates python3 kmod lsb-release build-essential dkms linux-headers-generic "linux-headers-$(uname -r)" amneziawg amneziawg-tools amneziawg-dkms amneziawg-dkms-dkms > /root/pkg-policy.txt 2>&1
apt-cache search amnezia > /root/apt-search-amnezia.txt 2>&1 || true
echo "--- amnezia search ---"; cat /root/apt-search-amnezia.txt || true

stage "Install base dependencies"
apt-get install -y --no-install-recommends nftables iproute2 util-linux coreutils wireguard-tools age curl openssl ca-certificates python3 iputils-ping jq lsb-release kmod > /root/apt-install.log 2>&1
apt_rc=$?
echo "apt_install_rc=$apt_rc"
if [ "$apt_rc" != 0 ]; then tail -60 /root/apt-install.log; fi
{
  echo "--- installed versions ---"
  dpkg-query -W -f='${Package}\t${Version}\t${Status}\n' nftables iproute2 util-linux coreutils wireguard-tools age curl openssl ca-certificates python3 iputils-ping jq lsb-release kmod 2>&1
  echo "--- tools ---"
  nft --version 2>&1 || true
  ip -V 2>&1 || true
  wg --version 2>&1 || true
  age --version 2>&1 || true
  python3 --version 2>&1 || true
  openssl version 2>&1 || true
  systemctl --version | head -1
} > /root/pkg-versions.txt 2>&1
cat /root/pkg-versions.txt

stage "Network capabilities, netns, TUN, nftables, WireGuard, AmneziaWG presence"
{
  ls -l /dev/net/tun 2>&1 || true
  [ -c /dev/net/tun ] && echo tun=yes || echo tun=no
  if ip netns add avari-probe 2>/dev/null; then echo ip_netns_add=ok; ip netns del avari-probe; else echo ip_netns_add=fail; fi
  if nft list ruleset >/dev/null 2>&1; then echo nftables=ok; else echo nftables=fail; fi
  modprobe wireguard 2>&1; echo wireguard_modprobe_rc=$?
  lsmod | grep -E '^wireguard' || true
  wg --version 2>&1 || true
  if ip link add avari-wg-test type wireguard 2>/dev/null; then echo wireguard_link_add=ok; ip link show avari-wg-test; ip link del avari-wg-test; else echo wireguard_link_add=fail; fi
  echo "--- amneziawg module presence ---"
  modinfo amneziawg 2>&1; echo modinfo_amneziawg_rc=$?
  modprobe amneziawg 2>&1; echo modprobe_amneziawg_rc=$?
  ip link add avari-awg-test type amneziawg 2>&1; echo awg_link_add_rc=$?
  lsmod | grep -E 'amneziawg|wireguard' || true
} > /root/capabilities.txt 2>&1
cat /root/capabilities.txt

stage "AmneziaWG source build attempt"
{
  echo "kernel=$(uname -r)"
  apt-cache policy "linux-headers-$(uname -r)" linux-headers-generic linux-headers-virtual 2>&1
  echo "headers_build_path=$(readlink -f /lib/modules/$(uname -r)/build 2>&1)"
} > /root/awg-env.txt 2>&1
apt-get install -y --no-install-recommends build-essential dkms "linux-headers-$(uname -r)" git make gcc pkg-config libc6-dev libelf-dev libmnl-dev libcap-dev > /root/awg-deps.log 2>&1
awg_deps_rc=$?
echo "awg_deps_rc=$awg_deps_rc" | tee -a /root/awg-deps.log
if [ "$awg_deps_rc" != 0 ]; then
  apt-get install -y --no-install-recommends linux-headers-generic >> /root/awg-deps.log 2>&1
  echo "headers_generic_rc=$?" | tee -a /root/awg-deps.log
fi
mkdir -p /root/awg-src/module /root/awg-src/tools
{
  echo "kernel_headers_dir:"
  ls -ld "/lib/modules/$(uname -r)/build" 2>&1 || true
  readlink -f "/lib/modules/$(uname -r)/build" 2>&1 || true
  echo "--- download pinned snapshots ---"
  am_mod_sha=e5c598f9dcfc8815a2fcce2a3557ae46456df2bcfd894287e0871f1220fbbd89
  am_tools_sha=22438f231d39ea27e4bdc69707ec3103357f3cecc9ad3eecba18a61e5b39c9b9
  if ! curl -fsSL --retry 2 --max-time 120 -o /root/awg-src/module.tar.gz "https://codeload.github.com/amnezia-vpn/amneziawg-linux-kernel-module/tar.gz/63ed35de3d3f135b17e8eae0b84949e7700303be"; then
    echo "github module download failed, using host cache"
    curl -fsSL --retry 2 --max-time 120 -o /root/awg-src/module.tar.gz "http://10.0.2.2:18080/assets/amneziawg-linux-kernel-module.tar.gz"
  fi
  if ! curl -fsSL --retry 2 --max-time 120 -o /root/awg-src/tools.tar.gz "https://codeload.github.com/amnezia-vpn/amneziawg-tools/tar.gz/ee0f0a9aa34ff0a0da4b3433b9512781cfe02843"; then
    echo "github tools download failed, using host cache"
    curl -fsSL --retry 2 --max-time 120 -o /root/awg-src/tools.tar.gz "http://10.0.2.2:18080/assets/amneziawg-tools.tar.gz"
  fi
  echo "$am_mod_sha  /root/awg-src/module.tar.gz" | sha256sum -c - 2>&1; echo "module_src_sha_rc=$?"
  echo "$am_tools_sha  /root/awg-src/tools.tar.gz" | sha256sum -c - 2>&1; echo "tools_src_sha_rc=$?"
  tar -xzf /root/awg-src/module.tar.gz -C /root/awg-src/module --strip-components=1
  tar -xzf /root/awg-src/tools.tar.gz -C /root/awg-src/tools --strip-components=1
} > /root/awg-download.log 2>&1
if [ -d "/lib/modules/$(uname -r)/build" ]; then
  ( cd /root/awg-src/module && make -j"$(nproc)" -C src module && make -C src module-install && depmod -a ) > /root/awg-module-build.log 2>&1
  mod_build_rc=$?
  echo "module_build_rc=$mod_build_rc" >> /root/awg-module-build.log
  if [ "$mod_build_rc" = 0 ]; then
    modprobe amneziawg >> /root/awg-module-build.log 2>&1
    echo "modprobe_after_build_rc=$?" >> /root/awg-module-build.log
    if lsmod | grep -q '^amneziawg'; then touch /root/awg-module-ok; fi
  fi
else
  echo "missing kernel headers directory /lib/modules/$(uname -r)/build" > /root/awg-module-build.log
fi
{
  echo "--- module load state ---"
  lsmod | grep -E '^amneziawg' || true
  modinfo amneziawg 2>&1 | head -20 || true
  if ip link add dev avari-awg-test type amneziawg 2>&1; then
    echo awg_link_create=ok
    ip link show avari-awg-test
    ip link del avari-awg-test
  else
    echo awg_link_create=fail
  fi
} > /root/awg-link.txt 2>&1
if [ -d /root/awg-src/tools/src ]; then
  ( cd /root/awg-src/tools && make -j"$(nproc)" -C src && make -C src WITH_WGQUICK=yes WITH_SYSTEMDUNITS=no install ) > /root/awg-tools-build.log 2>&1
  tools_build_rc=$?
  echo "tools_build_rc=$tools_build_rc" >> /root/awg-tools-build.log
  if [ "$tools_build_rc" = 0 ]; then
    awg --version >> /root/awg-tools-build.log 2>&1
    command -v awg-quick >> /root/awg-tools-build.log 2>&1 || true
    awg genkey | awg pubkey >/dev/null 2>&1 && echo "awg_genkey_pubkey=ok" >> /root/awg-tools-build.log || echo "awg_genkey_pubkey=fail" >> /root/awg-tools-build.log
  fi
else
  echo "tools source missing" > /root/awg-tools-build.log
fi
if [ -f /root/awg-module-ok ] && command -v awg >/dev/null 2>&1; then
  record awg_module_build PASS
  record awg_tools_build PASS
else
  record awg_module_build FAIL
  record awg_tools_build "$(grep -E 'tools_build_rc=' /root/awg-tools-build.log | tail -1 || echo FAIL)"
fi
echo "--- module build tail ---"; tail -25 /root/awg-module-build.log || true
echo "--- tools build tail ---"; tail -15 /root/awg-tools-build.log || true

stage "Install release scripts, packaging and public key per runbook"
install -d -m 0755 /usr/local/libexec/avari/scripts/release /usr/local/libexec/avari/packaging/release /usr/local/libexec/avari/packaging/systemd /etc/avari-cluster-updater /opt/avari-release
install -m 0755 "$SEED"/scripts/release/*.sh /usr/local/libexec/avari/scripts/release/
install -m 0644 "$SEED"/packaging/release/compat.json /usr/local/libexec/avari/packaging/release/
install -m 0755 "$SEED"/packaging/systemd/check-legacy "$SEED"/packaging/systemd/maintenance /usr/local/libexec/avari/
install -m 0644 "$SEED"/packaging/systemd/avari-*.service "$SEED"/packaging/systemd/avari-cluster-updater.timer /usr/local/libexec/avari/packaging/systemd/
install -m 0644 "$SEED"/public-key.pem /etc/avari-cluster-updater/release-public-key.pem
install -d -m 0755 /opt/avari-release/scripts/release /opt/avari-release/packaging/release /opt/avari-release/packaging/systemd /opt/avari-release/bundle
cp -a "$SEED"/scripts/release/. /opt/avari-release/scripts/release/
cp -a "$SEED"/packaging/. /opt/avari-release/packaging/

stage "Download published release bundle and verify checksums"
BUNDLE_NAME="avari-${REL}-linux-${ARCH}.tar.gz"
mkdir -p /root/release
curl -fsSL --retry 3 --max-time 300 -o "/root/release/$BUNDLE_NAME" "http://10.0.2.2:18080/assets/$BUNDLE_NAME"
dl_rc=$?
{
  echo "download_rc=$dl_rc"
  if [ "$dl_rc" = 0 ]; then
    echo "$EXPECTED_SHA  /root/release/$BUNDLE_NAME" | sha256sum -c - 2>&1
    echo "tarball_sha_rc=$?"
    tar -xzf "/root/release/$BUNDLE_NAME" -C /opt/avari-release/bundle 2>&1
    echo "extract_rc=$?"
    ( cd /opt/avari-release/bundle && sha256sum -c SHA256SUMS ) 2>&1
    echo "bundle_sha_rc=$?"
  fi
} > /root/release-download.txt 2>&1
cat /root/release-download.txt
[ "$dl_rc" = 0 ] && grep -q 'tarball_sha_rc=0' /root/release-download.txt && grep -q 'bundle_sha_rc=0' /root/release-download.txt || die "release bundle download/verification failed"
record release_bundle_sha256 PASS

stage "Create service accounts and synthetic PKI/configs"
for u in avari-node avari-runtime avari-collector avari-probe; do
  id -u "$u" >/dev/null 2>&1 || useradd --system --user-group --no-create-home --shell /usr/sbin/nologin "$u"
done
install -d -m 700 /root/service-lab
install -m 700 "$SEED"/replay /root/service-lab/replay
install -m 700 /opt/avari-release/bundle/avari-membership /root/service-lab/avari-membership
( cd /root/service-lab && AVARI_SERVICE_FIXTURE=yes ./replay -test.run '^TestServiceFixture$' ) > /root/fixture.log 2>&1
fix_rc=$?
echo "fixture_rc=$fix_rc" >> /root/fixture.log
[ "$fix_rc" = 0 ] || die "synthetic fixture generation failed"
install -d -m 750 -g avari-node /etc/avari-node
for f in node.json node.key node.crt result.key ca.crt operator.crt; do
  install -m 640 -g avari-node "/root/service-lab/$f" "/etc/avari-node/$f"
done
install -m 600 /root/service-lab/operator.key /root/service-lab/operator.key
install -d -m 700 /etc/avari-runtime
head -c 32 /dev/urandom > /etc/avari-runtime/key
chmod 600 /etc/avari-runtime/key
chown root:root /etc/avari-runtime/key
printf 'AVARI_RUNTIME_ARGS="-owner b -node-uid %s -observer-uid 65533 -mieru-listen 127.0.0.1:24445 -mieru-endpoint 127.0.0.1:24445 -mieru-allow 127.0.0.1/32"\n' "$(id -u avari-node)" > /etc/avari-runtime/runtime.env
chmod 600 /etc/avari-runtime/runtime.env
install -d -m 750 -g avari-collector /etc/avari-collector
install -d -m 750 -g avari-probe /etc/avari-probe
token=$(openssl rand -hex 24)
api=$(openssl rand -hex 24)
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

stage "check-config.sh (positive and negative cases)"
sh /opt/avari-release/scripts/release/check-config.sh \
 --node-config /etc/avari-node/node.json \
 --runtime-env /etc/avari-runtime/runtime.env \
 --collector-env /etc/avari-collector/collector.env \
 --probe-env /etc/avari-probe/probe.env > /root/check-config.log 2>&1
cc_rc=$?
echo "check_config_rc=$cc_rc" >> /root/check-config.log
mkdir -p /root/negative
cp /etc/avari-node/node.json /root/negative/node.json
chmod 644 /root/negative/node.json
sh /opt/avari-release/scripts/release/check-config.sh --node-config /root/negative/node.json > /root/check-config-badperm.log 2>&1
echo "badperm_rc=$?" >> /root/check-config-badperm.log
cp /etc/avari-runtime/runtime.env /root/negative/runtime.env
chmod 600 /root/negative/runtime.env
printf 'BOT_TOKEN=synthetic-literal\n' >> /root/negative/runtime.env
sh /opt/avari-release/scripts/release/check-config.sh --runtime-env /root/negative/runtime.env > /root/check-config-badsecret.log 2>&1
echo "badsecret_rc=$?" >> /root/check-config-badsecret.log
[ "$cc_rc" = 0 ] && record check_config PASS || record check_config FAIL
grep -q 'badperm_rc=1' /root/check-config-badperm.log && grep -q 'badsecret_rc=1' /root/check-config-badsecret.log && record check_config_negative PASS || record check_config_negative FAIL

stage "Mask legacy unit and deploy release with --activate"
systemctl mask avari-server-gate.service > /root/mask-legacy.log 2>&1
echo "mask_rc=$?" >> /root/mask-legacy.log
systemctl daemon-reload
sh /opt/avari-release/scripts/release/deploy.sh --version "$REL" --bundle /opt/avari-release/bundle --activate > /root/deploy.log 2>&1
deploy_rc=$?
echo "deploy_rc=$deploy_rc" >> /root/deploy.log
cat /root/deploy.log
if [ "$deploy_rc" = 0 ]; then record deploy_activate PASS; else record deploy_activate FAIL; fi
systemctl mask avari-server-gate.service >/dev/null 2>&1 || true
systemctl daemon-reload

stage "Wait for Node readiness"
ready_ok=0
for i in $(seq 1 300); do
  code=$(curl -sS -o /dev/null -w '%{http_code}' --max-time 5 --cacert /root/service-lab/ca.crt --cert /root/service-lab/operator.crt --key /root/service-lab/operator.key https://localhost:28443/ready 2>/dev/null || true)
  if [ "$code" = 204 ]; then ready_ok=1; break; fi
  if [ $((i % 15)) = 0 ]; then echo "waiting ready attempt=$i code=${code:-none}"; upload "$LOG" progress.log; fi
  sleep 1
done
echo "node_ready=$ready_ok"
[ "$ready_ok" = 1 ] && record node_ready PASS || { record node_ready FAIL; echo "node not ready; dumping status"; systemctl --no-pager --full status avari-runtime.service avari-node.service avari-collector.service avari-probe.service || true; }

stage "smoke.sh and diagnose.sh"
sh /opt/avari-release/scripts/release/smoke.sh \
 --node-url https://localhost:28443 \
 --ca /root/service-lab/ca.crt --cert /root/service-lab/operator.crt --key /root/service-lab/operator.key \
 --collector-url http://127.0.0.1:8091 --api-token-file /etc/avari-collector/api-token > /root/smoke.log 2>&1
smoke_rc=$?
echo "smoke_rc=$smoke_rc" >> /root/smoke.log
cat /root/smoke.log
[ "$smoke_rc" = 0 ] && record smoke PASS || record smoke FAIL
sh /opt/avari-release/scripts/release/diagnose.sh \
 --node-url https://localhost:28443 --collector-url http://127.0.0.1:8091 \
 --api-token-file /etc/avari-collector/api-token > /root/diagnose.log 2>&1
diag_rc=$?
echo "diagnose_rc=$diag_rc" >> /root/diagnose.log
cat /root/diagnose.log
grep -q 'current=releases/0.1.0-rc.1' /root/diagnose.log && [ "$diag_rc" = 0 ] && record diagnose PASS || record diagnose FAIL

stage "Collector Probe delivery (Probe -> Collector)"
body=""
for i in $(seq 1 120); do
  body=$(curl -fsS --max-time 5 -H "Authorization: Bearer $(cat /etc/avari-collector/api-token)" http://127.0.0.1:8091/api/v1/monitoring/status 2>/dev/null || true)
  [[ "$body" == *'"probe-local-1"'* ]] && break
  sleep 1
done
printf '%s\n' "$body" > /root/probe-status.json
if [[ "$body" == *'"probe-local-1"'* ]]; then record probe_delivery PASS; else record probe_delivery FAIL; fi

stage "systemd units, permissions, listeners and peers"
for u in avari-runtime.service avari-node.service avari-collector.service avari-probe.service; do
  echo "### $u"
  echo "active=$(systemctl is-active "$u" 2>&1) enabled=$(systemctl is-enabled "$u" 2>&1)"
  systemctl show "$u" -p User -p Group -p MainPID -p ActiveState -p SubState -p NoNewPrivileges -p ProtectSystem -p CapabilityBoundingSet -p StateDirectory -p EnvironmentFile 2>&1
done > /root/systemd.txt
systemd-analyze verify /etc/systemd/system/avari-runtime.service /etc/systemd/system/avari-node.service /etc/systemd/system/avari-collector.service /etc/systemd/system/avari-probe.service /etc/systemd/system/avari-cluster-updater.service /etc/systemd/system/avari-cluster-updater.timer > /root/service-units-verify.log 2>&1
echo "verify_rc=$?" >> /root/service-units-verify.log
{
  ps -eo user,pid,comm,args | grep -E 'avari-(node|runtime|collector|probe)' | grep -v grep || true
  echo "--- socket/files ---"
  ls -la /run/avari-runtime 2>&1 || true
  ls -ld /var/lib/avari-node /var/lib/avari-runtime /var/lib/avari-collector /var/lib/avari-probe 2>&1 || true
  echo "--- permissions ---"
  stat -c '%a %U:%G %n' /etc/avari-node /etc/avari-node/node.json /etc/avari-node/node.key /etc/avari-node/node.crt /etc/avari-node/result.key /etc/avari-node/ca.crt /etc/avari-node/operator.crt /etc/avari-runtime /etc/avari-runtime/runtime.env /etc/avari-runtime/key /etc/avari-collector /etc/avari-collector/collector.env /etc/avari-collector/api-token /etc/avari-collector/probe-tokens.json /etc/avari-probe /etc/avari-probe/probe.env /etc/avari-probe/token /etc/avari-cluster-updater /etc/avari-cluster-updater/release-public-key.pem 2>&1
} > /root/perms.txt 2>&1
ss -lntup > /root/listeners.txt 2>&1 || true
journalctl -u avari-runtime.service -u avari-node.service -u avari-collector.service -u avari-probe.service -n 60 --no-pager > /root/journal.txt 2>&1 || true
{
  echo "--- protected endpoint /api/v1/operations/compat-probe without client cert (expect 403) ---"
  curl -sS -o /dev/null -w 'no_cert_http=%{http_code}\n' --max-time 5 --cacert /root/service-lab/ca.crt https://localhost:28443/api/v1/operations/compat-probe 2>&1
  echo "rc=$?"
  echo "--- protected endpoint /api/v1/operations/compat-probe with operator cert (expect 404 auth passed) ---"
  curl -sS -o /dev/null -w 'operator_http=%{http_code}\n' --max-time 5 --cacert /root/service-lab/ca.crt --cert /root/service-lab/operator.crt --key /root/service-lab/operator.key https://localhost:28443/api/v1/operations/compat-probe 2>&1
  echo "rc=$?"
  echo "--- protected endpoint /api/v1/operations/compat-probe with untrusted self-signed client cert (expect TLS reject) ---"
  openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -nodes -days 1 -subj /CN=untrusted -keyout /root/negative/bad.key -out /root/negative/bad.crt >/dev/null 2>&1
  curl -sS -o /dev/null -w 'untrusted_http=%{http_code}\n' --max-time 5 --cacert /root/service-lab/ca.crt --cert /root/negative/bad.crt --key /root/negative/bad.key https://localhost:28443/api/v1/operations/compat-probe 2>&1
  echo "rc=$?"
  echo "--- public endpoint /api/v1/node without client cert (expect 200 by design) ---"
  curl -sS -o /dev/null -w 'public_http=%{http_code}\n' --max-time 5 --cacert /root/service-lab/ca.crt https://localhost:28443/api/v1/node 2>&1
  echo "rc=$?"
} > /root/mtls.txt 2>&1
grep -q '^active=active' /root/systemd.txt && record systemd_units_active PASS || record systemd_units_active FAIL
grep -q 'no_cert_http=403' /root/mtls.txt && grep -q 'operator_http=404' /root/mtls.txt && grep -q 'untrusted_http=000' /root/mtls.txt && grep -q 'public_http=200' /root/mtls.txt && record mtls_peers PASS || record mtls_peers FAIL

stage "Runtime observer capabilities and socket permissions"
caps_json() {
  local sock=$1 out=$2
  setpriv --reuid=65533 --regid=65533 --clear-groups --no-new-privs python3 -I - "$sock" > "$out" 2>"$out.err" <<'PY'
import http.client,json,socket,sys
path=sys.argv[1]
c=http.client.HTTPConnection("localhost",timeout=8)
c.sock=socket.socket(socket.AF_UNIX)
c.sock.settimeout(8)
c.sock.connect(path)
c.request("POST","/runtime/v1/capabilities","{}",{"Content-Type":"application/json"})
r=c.getresponse(); data=r.read()
if r.status!=200:
    raise SystemExit("status %d: %s" % (r.status, data[:200].decode(errors="replace")))
print(data.decode())
PY
}
caps_json /run/avari-runtime/runtime.sock.read /root/runtime-caps-mieru.json
caps_rc=$?
echo "caps_rc=$caps_rc"
cat /root/runtime-caps-mieru.json 2>/dev/null || true
cat /root/runtime-caps-mieru.json.err 2>/dev/null || true
setpriv --reuid=65533 --regid=65533 --clear-groups --no-new-privs python3 -I - > /root/runtime-perm.txt 2>&1 <<'PY'
import socket
s=socket.socket(socket.AF_UNIX)
s.settimeout(2)
try:
    s.connect("/run/avari-runtime/runtime.sock")
    print("observer_writer=ALLOWED")
except PermissionError as e:
    print("observer_writer=DENIED", e)
except OSError as e:
    print("observer_writer=DENIED_OTHER", e)
PY
python3 - <<'PY' > /root/protocols.txt 2>&1
import json
d=json.load(open("/root/runtime-caps-mieru.json"))
print("mieRU_protocols="+",".join(d.get("protocols",[])))
print("export="+str(d.get("export")))
PY
[ "$caps_rc" = 0 ] && grep -q '"mieru"' /root/runtime-caps-mieru.json && record runtime_mieru_adapter PASS || record runtime_mieru_adapter FAIL

stage "Runtime protocol adapters: add Hy2"
systemctl stop avari-node.service
install -d -m 700 /etc/avari-runtime/tls
openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -nodes -days 1 \
  -subj /CN=hy2.test -addext subjectAltName=DNS:hy2.test \
  -keyout /etc/avari-runtime/tls/hy2.key -out /etc/avari-runtime/tls/hy2.crt >/dev/null 2>&1
chmod 600 /etc/avari-runtime/tls/hy2.key /etc/avari-runtime/tls/hy2.crt
NODE_UID=$(id -u avari-node)
printf 'AVARI_RUNTIME_ARGS="-owner b -node-uid %s -observer-uid 65533 -mieru-listen 127.0.0.1:24445 -mieru-endpoint 127.0.0.1:24445 -mieru-allow 127.0.0.1/32 -hy2-listen 127.0.0.1:24443 -hy2-endpoint 127.0.0.1:24443 -hy2-name hy2.test -hy2-allow 127.0.0.1/32 -hy2-cert /etc/avari-runtime/tls/hy2.crt -hy2-key /etc/avari-runtime/tls/hy2.key"\n' "$NODE_UID" > /etc/avari-runtime/runtime.env
chmod 600 /etc/avari-runtime/runtime.env
systemctl restart avari-runtime.service
rt_rc=0
for i in $(seq 1 60); do
  if [ "$(systemctl is-active avari-runtime.service 2>/dev/null)" = active ] && [ -S /run/avari-runtime/runtime.sock.read ]; then break; fi
  sleep 0.5
done
[ "$(systemctl is-active avari-runtime.service 2>/dev/null)" = active ] || rt_rc=1
sleep 1
caps_json /run/avari-runtime/runtime.sock.read /root/runtime-caps-hy2.json
caps_hy2_rc=$?
cat /root/runtime-caps-hy2.json 2>/dev/null || true
cat /root/runtime-caps-hy2.json.err 2>/dev/null || true
[ "$rt_rc" = 0 ] && [ "$caps_hy2_rc" = 0 ] && grep -q '"hy2"' /root/runtime-caps-hy2.json && record runtime_hy2_adapter PASS || record runtime_hy2_adapter FAIL
if [ "$rt_rc" != 0 ]; then journalctl -u avari-runtime.service -n 40 --no-pager || true; fi
systemctl start avari-node.service || true

stage "Runtime protocol adapters: add VLESS+REALITY"
head -c 32 /dev/urandom > /etc/avari-runtime/vless.key
chmod 600 /etc/avari-runtime/vless.key
short_id=$(openssl rand -hex 8)
printf 'AVARI_RUNTIME_ARGS="-owner b -node-uid %s -observer-uid 65533 -mieru-listen 127.0.0.1:24445 -mieru-endpoint 127.0.0.1:24445 -mieru-allow 127.0.0.1/32 -hy2-listen 127.0.0.1:24443 -hy2-endpoint 127.0.0.1:24443 -hy2-name hy2.test -hy2-allow 127.0.0.1/32 -hy2-cert /etc/avari-runtime/tls/hy2.crt -hy2-key /etc/avari-runtime/tls/hy2.key -vless-listen 127.0.0.1:24448 -vless-endpoint 127.0.0.1:24448 -vless-target 127.0.0.1:24449 -vless-sni synthetic.test -vless-key /etc/avari-runtime/vless.key -vless-short-id %s -vless-allow 127.0.0.1/32"\n' "$NODE_UID" "$short_id" > /etc/avari-runtime/runtime.env
chmod 600 /etc/avari-runtime/runtime.env
unset short_id
systemctl stop avari-node.service
systemctl restart avari-runtime.service
rt_rc=0
for i in $(seq 1 60); do
  if [ "$(systemctl is-active avari-runtime.service 2>/dev/null)" = active ] && [ -S /run/avari-runtime/runtime.sock.read ]; then break; fi
  sleep 0.5
done
[ "$(systemctl is-active avari-runtime.service 2>/dev/null)" = active ] || rt_rc=1
sleep 1
caps_json /run/avari-runtime/runtime.sock.read /root/runtime-caps-vless.json
caps_vless_rc=$?
cat /root/runtime-caps-vless.json 2>/dev/null || true
cat /root/runtime-caps-vless.json.err 2>/dev/null || true
[ "$rt_rc" = 0 ] && [ "$caps_vless_rc" = 0 ] && grep -q '"vless"' /root/runtime-caps-vless.json && grep -q '"hy2"' /root/runtime-caps-vless.json && grep -q '"mieru"' /root/runtime-caps-vless.json && record runtime_vless_adapter PASS || record runtime_vless_adapter FAIL
if [ "$rt_rc" != 0 ]; then journalctl -u avari-runtime.service -n 40 --no-pager || true; fi
systemctl start avari-node.service || true
sleep 2
ss -lntup > /root/listeners.txt 2>&1 || true

stage "Runtime AmneziaWG adapter / module integration"
{
  echo "--- module link test ---"
  cat /root/awg-link.txt 2>/dev/null || true
  if [ -f /root/awg-module-ok ] && command -v awg >/dev/null 2>&1; then
    set -e
    awg genkey > /root/awg-server.key
    chmod 600 /root/awg-server.key
    pub=$(awg pubkey < /root/awg-server.key)
    cat > /root/awg-server.conf <<EOF
[Interface]
PrivateKey = $(cat /root/awg-server.key)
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
EOF
    ip link add dev avari_awg_e2e type amneziawg
    awg setconf avari_awg_e2e /root/awg-server.conf
    ip addr add 10.77.0.1/24 dev avari_awg_e2e
    ip link set avari_awg_e2e up
    {
      echo "--- awg show public-key ---"
      awg show avari_awg_e2e public-key; echo "show_pub_rc=$?"
      echo "--- awg show allowed-ips ---"
      awg show avari_awg_e2e allowed-ips; echo "show_allowed_rc=$?"
      echo "--- awg showconf ---"
      awg showconf avari_awg_e2e 2>&1 | sed -e 's/PrivateKey = .*/PrivateKey = <redacted>/'
    } > /root/awg-verify.txt 2>&1
    set +e
    echo "awg_interface_up=ok"
    # Start a temporary runtime with the AWG adapter in a private state/socket.
    install -d -m 700 /var/lib/avari-awgtest
    install -d -m 711 /run/avari-awgtest
    timeout 20 /usr/local/libexec/avari/current/avari-runtime -owner b -node-uid "$NODE_UID" -observer-uid 65533 \
      -interface avari_awg_e2e -public-key "$pub" -endpoint 127.0.0.1:51820 -pool 10.77.0.0/24 \
      -awg "$(command -v awg)" -vault-key /etc/avari-runtime/key \
      -state /var/lib/avari-awgtest -socket /run/avari-awgtest/runtime.sock > /root/awg-runtime-test.log 2>&1 &
    rtpid=$!
    sleep 2
    echo "runtime_pid_alive=$(kill -0 "$rtpid" 2>/dev/null && echo yes || echo no)"
    if kill -0 "$rtpid" 2>/dev/null; then
      caps_json /run/avari-awgtest/runtime.sock.read /root/runtime-caps-awg.json
      echo "awg_caps_rc=$?"
      cat /root/runtime-caps-awg.json 2>/dev/null || true
      cat /root/runtime-caps-awg.json.err 2>/dev/null || true
    fi
    kill "$rtpid" 2>/dev/null || true
    wait "$rtpid" 2>/dev/null || true
    ip link del avari_awg_e2e 2>/dev/null || true
    set -e
  else
    echo "awg_module_loaded=no; skipping runtime AWG adapter start"
  fi
  set +e
} > /root/awg-runtime-test.log 2>&1
cat /root/awg-runtime-test.log
if [ -f /root/runtime-caps-awg.json ] && grep -q '"awg"' /root/runtime-caps-awg.json; then
  record runtime_awg_adapter PASS
elif [ -f /root/awg-module-ok ] && command -v awg >/dev/null 2>&1; then
  record runtime_awg_adapter PARTIAL
else
  record runtime_awg_adapter FAIL_MODULE_UNAVAILABLE
fi

stage "Final smoke after protocol adapter changes"
sh /opt/avari-release/scripts/release/smoke.sh \
 --node-url https://localhost:28443 \
 --ca /root/service-lab/ca.crt --cert /root/service-lab/operator.crt --key /root/service-lab/operator.key \
 --collector-url http://127.0.0.1:8091 --api-token-file /etc/avari-collector/api-token > /root/smoke-after.log 2>&1
sa_rc=$?
echo "smoke_after_rc=$sa_rc" >> /root/smoke-after.log
sh /opt/avari-release/scripts/release/diagnose.sh \
 --node-url https://localhost:28443 --collector-url http://127.0.0.1:8091 \
 --api-token-file /etc/avari-collector/api-token > /root/diagnose-after.log 2>&1
echo "diagnose_after_rc=$?" >> /root/diagnose-after.log
[ "$sa_rc" = 0 ] && record smoke_after_protocols PASS || record smoke_after_protocols FAIL

stage "avari-cluster-updater verify-manifest and check"
mkdir -p /root/updater
curl -fsSL --retry 2 --max-time 60 -o /root/updater/release-manifest.json "https://github.com/OstKost/avari-cluster/releases/download/v0.1.0-rc.1/release-manifest.json" > /root/updater-verify.log 2>&1
echo "manifest_dl_rc=$?" >> /root/updater-verify.log
curl -fsSL --retry 2 --max-time 60 -o /root/updater/release-manifest.json.sig "https://github.com/OstKost/avari-cluster/releases/download/v0.1.0-rc.1/release-manifest.json.sig" >> /root/updater-verify.log 2>&1
echo "sig_dl_rc=$?" >> /root/updater-verify.log
install -d -m 0700 /var/lib/avari-cluster-updater /var/cache/avari-cluster-updater
cat > /etc/avari-cluster-updater/config.json <<'JSON'
{
  "manifest_url": "https://github.com/OstKost/avari-cluster/releases/download/v0.1.0-rc.1/release-manifest.json",
  "public_key_file": "/etc/avari-cluster-updater/release-public-key.pem",
  "channel": "rc",
  "state_file": "/var/lib/avari-cluster-updater/state.json",
  "staging_dir": "/var/cache/avari-cluster-updater",
  "root": "/",
  "prefix": "/usr/local/libexec/avari",
  "compat_file": "/usr/local/libexec/avari/packaging/release/compat.json",
  "upgrade_script": "/usr/local/libexec/avari/scripts/release/upgrade.sh",
  "http_timeout": "2m",
  "command_timeout": "10m",
  "pre_apply_commands": [],
  "post_apply_commands": [],
  "healthcheck_commands": []
}
JSON
chmod 600 /etc/avari-cluster-updater/config.json
UP=/usr/local/libexec/avari/avari-cluster-updater
if [ ! -x "$UP" ]; then UP=/usr/local/libexec/avari/current/avari-cluster-updater; fi
echo "updater_path=$UP" >> /root/updater-verify.log
"$UP" version >> /root/updater-verify.log 2>&1
"$UP" verify-manifest --public-key-file /etc/avari-cluster-updater/release-public-key.pem \
 --in /root/updater/release-manifest.json --signature /root/updater/release-manifest.json.sig >> /root/updater-verify.log 2>&1
verify_rc=$?
echo "verify_manifest_rc=$verify_rc" >> /root/updater-verify.log
# Negative: tampered manifest must be rejected.
printf ' ' >> /root/updater/release-manifest.json
"$UP" verify-manifest --public-key-file /etc/avari-cluster-updater/release-public-key.pem \
 --in /root/updater/release-manifest.json --signature /root/updater/release-manifest.json.sig > /root/updater-negative.log 2>&1
echo "tampered_verify_rc=$?" >> /root/updater-negative.log
cp /etc/avari-cluster-updater/config.json /root/negative/updater-config.json
chmod 666 /root/negative/updater-config.json
"$UP" check --config /root/negative/updater-config.json >> /root/updater-negative.log 2>&1
echo "bad_config_mode_rc=$?" >> /root/updater-negative.log
# Restore the genuine manifest for check.
curl -fsSL --retry 2 --max-time 60 -o /root/updater/release-manifest.json "https://github.com/OstKost/avari-cluster/releases/download/v0.1.0-rc.1/release-manifest.json"
"$UP" check --config /etc/avari-cluster-updater/config.json > /root/updater-check.log 2>&1
check_rc=$?
echo "check_rc=$check_rc" >> /root/updater-check.log
cat /root/updater-check.log
[ "$verify_rc" = 0 ] && record updater_verify_manifest PASS || record updater_verify_manifest FAIL
[ "$check_rc" = 0 ] && grep -q 'up-to-date current=0.1.0-rc.1 available=0.1.0-rc.1' /root/updater-check.log && record updater_check PASS || record updater_check FAIL
grep -q 'tampered_verify_rc=1' /root/updater-negative.log && grep -q 'bad_config_mode_rc=1' /root/updater-negative.log && record updater_negative PASS || record updater_negative FAIL

stage "avari-cluster-updater systemd timer/service (no-op apply)"
systemctl enable --now avari-cluster-updater.timer > /root/updater-service.txt 2>&1
echo "timer_enable_rc=$?" >> /root/updater-service.txt
systemctl is-active avari-cluster-updater.timer >> /root/updater-service.txt 2>&1 || true
systemctl is-enabled avari-cluster-updater.timer >> /root/updater-service.txt 2>&1 || true
systemctl start avari-cluster-updater.service >> /root/updater-service.txt 2>&1
svc_rc=$?
echo "service_start_rc=$svc_rc" >> /root/updater-service.txt
systemctl show avari-cluster-updater.service -p ActiveState -p Result -p ExecMainStatus -p MainPID >> /root/updater-service.txt 2>&1
journalctl -u avari-cluster-updater.service -n 30 --no-pager >> /root/updater-service.txt 2>&1 || true
systemctl disable --now avari-cluster-updater.timer >> /root/updater-service.txt 2>&1 || true
[ "$svc_rc" = 0 ] && record updater_systemd_unit PASS || record updater_systemd_unit FAIL
cp /var/lib/avari-cluster-updater/state.json /root/updater-state.json 2>/dev/null || true

if [ "${DO_APPLY:-0}" = 1 ]; then
  stage "avari-cluster-updater apply --force same accepted version"
  timeout 600 "$UP" apply --config /etc/avari-cluster-updater/config.json --version 0.1.0-rc.1 --force > /root/updater-apply.log 2>&1
  apply_rc=$?
  echo "apply_rc=$apply_rc" >> /root/updater-apply.log
  cat /root/updater-apply.log
  [ "$apply_rc" = 0 ] && grep -q 'applied from=0.1.0-rc.1 to=0.1.0-rc.1' /root/updater-apply.log && record updater_apply_force PASS || record updater_apply_force FAIL
else
  echo "updater apply skipped (DO_APPLY=0)" > /root/updater-apply.log
  record updater_apply_force SKIPPED
fi

stage "Final checks"
record os_release "$(grep -E '^PRETTY_NAME=' /etc/os-release | cut -d= -f2- | tr -d '"')"
record kernel "$(uname -r)"
record arch "$(dpkg --print-architecture)"
record awg_module_present "$([ -f /root/awg-module-ok ] && echo yes || echo no)"
upload_all
echo "AVARI_UBUNTU_DONE"
