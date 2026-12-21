#!/bin/bash
set -Eeuo pipefail
[[ $(cat /var/lib/cloud/data/instance-id) =~ ^avari-[a-f0-9]{32}$ && $(uname -m) == aarch64 && -c /dev/ttyAMA0 ]] || exit 1
systemctl mask --runtime --now serial-getty@ttyAMA0.service
umask 077
exec >/run/avari-release.log 2>&1
finish(){
 trap - EXIT
 if [[ $1 != 0 ]]; then
  tail -40 /run/avari-release.log >/dev/ttyAMA0 || true
  printf '\nAVARI_DIRECT FAILED %d\n' "$2" >/dev/ttyAMA0
 fi
 systemctl --no-block poweroff
}
trap 'finish "$?" "${failed:-$LINENO}"' EXIT
trap 'failed=$LINENO' ERR
mkdir /run/lab-seed
mount -t iso9660 -o ro,nosuid,nodev,noexec /dev/disk/by-label/cidata /run/lab-seed
mkdir -p /opt/avari-release
cp -a /run/lab-seed/bundle /run/lab-seed/scripts /run/lab-seed/packaging /opt/avari-release/
if [[ -f /opt/avari-release/bundle/sha256sums && ! -f /opt/avari-release/bundle/SHA256SUMS ]]; then
 mv /opt/avari-release/bundle/sha256sums /opt/avari-release/bundle/SHA256SUMS
fi
for u in avari-node avari-runtime avari-collector avari-probe; do
 id -u "$u" >/dev/null 2>&1 || useradd --system --user-group --no-create-home --shell /usr/sbin/nologin "$u"
done
# Generate synthetic Node/membership fixture and configs inside the guest.
install -d -m 700 /root/service-lab
install -m 700 /opt/avari-release/bundle/replay /root/service-lab/replay
install -m 700 /opt/avari-release/bundle/avari-membership /root/service-lab/avari-membership
(
 cd /root/service-lab
 AVARI_SERVICE_FIXTURE=yes ./replay -test.run '^TestServiceFixture$'
 install -d -m 750 -g avari-node /etc/avari-node
 install -m 640 -g avari-node node.json node.key node.crt result.key ca.crt operator.crt /etc/avari-node/
)
# Versioned deployment of Node, runtime/Gate, Collector and Probe.
sh /opt/avari-release/scripts/release/deploy.sh --version 0.1.0-rc.1 --bundle /opt/avari-release/bundle --no-systemd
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
systemctl enable avari-runtime.service avari-node.service avari-collector.service avari-probe.service
if ! systemctl start avari-runtime.service avari-node.service avari-collector.service avari-probe.service; then
 systemctl --no-pager --full status avari-runtime.service avari-node.service avari-collector.service avari-probe.service >/dev/ttyAMA0 || true
 journalctl -u avari-runtime.service -u avari-node.service -u avari-collector.service -u avari-probe.service -n 40 --no-pager >/dev/ttyAMA0 || true
 exit 1
fi
for i in {1..150}; do
 if if ! curl -fsS http://127.0.0.1:8091/readyz >/dev/null; then
 journalctl -u avari-collector.service -n 40 --no-pager >/dev/ttyAMA0 || true
 systemctl --no-pager --full status avari-collector.service avari-probe.service avari-node.service avari-runtime.service >/dev/ttyAMA0 || true
 exit 1
fi 2>&1; then break; fi
 sleep .2
done
if ! curl -fsS http://127.0.0.1:8091/readyz >/dev/null; then
 journalctl -u avari-collector.service -n 40 --no-pager >/dev/ttyAMA0 || true
 systemctl --no-pager --full status avari-collector.service avari-probe.service avari-node.service avari-runtime.service >/dev/ttyAMA0 || true
 exit 1
fi
for i in {1..150}; do
 if curl -fsS --cacert /root/service-lab/ca.crt --cert /root/service-lab/operator.crt --key /root/service-lab/operator.key https://localhost:28443/live >/dev/null 2>&1; then break; fi
 sleep .2
done
sh /opt/avari-release/scripts/release/smoke.sh \
 --node-url https://localhost:28443 \
 --ca /root/service-lab/ca.crt --cert /root/service-lab/operator.crt --key /root/service-lab/operator.key \
 --collector-url http://127.0.0.1:8091 --api-token-file /etc/avari-collector/api-token
sh /opt/avari-release/scripts/release/diagnose.sh \
 --node-url https://localhost:28443 --collector-url http://127.0.0.1:8091 \
 --api-token-file /etc/avari-collector/api-token >/run/diagnose.log
grep -q 'current=releases/0.1.0-rc.1' /run/diagnose.log
body=
for i in {1..100}; do
 body=$(curl -fsS -H "Authorization: Bearer $(cat /etc/avari-collector/api-token)" http://127.0.0.1:8091/api/v1/monitoring/status || true)
 [[ $body == *'"probe-local-1"'* ]] && break
 sleep .2
done
[[ $body == *'"probe-local-1"'* ]]
printf '\nAVARI_DIRECT RELEASE\n' >/dev/ttyAMA0
