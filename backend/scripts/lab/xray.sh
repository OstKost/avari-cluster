#!/bin/bash
set -Eeuo pipefail
[[ $(cat /var/lib/cloud/data/instance-id) =~ ^avari-[a-f0-9]{32}$ && $(uname -m) == aarch64 && -c /dev/ttyAMA0 ]] || exit 1
systemctl mask --runtime --now serial-getty@ttyAMA0.service
umask 077
exec >/run/avari-xray.log 2>&1
finish(){
 trap - EXIT
 if [[ $1 != 0 ]]; then
  if [[ -f /run/xray-result ]]; then
   grep -Eo '(core_test|xray_test|port_test)\.go:[0-9]+|^--- FAIL: Test(Xray(Direct|Sessions)|VLESSPort)|^panic: runtime error' /run/xray-result | head -6 >/dev/ttyAMA0 || true
  fi
  printf '\nAVARI_DIRECT FAILED %d\n' "$2" >/dev/ttyAMA0
 fi
 systemctl --no-block poweroff
}
trap 'finish "$?" "${failed:-$LINENO}"' EXIT
trap 'failed=$LINENO' ERR
mkdir /run/lab-seed
mount -t iso9660 -o ro,nosuid,nodev,noexec /dev/disk/by-label/cidata /run/lab-seed
base=/usr/local/libexec/avari-lab
install -D -m 755 /run/lab-seed/xray "$base/xray"
install -m 755 /run/lab-seed/xray-test "$base/xray-test"
cd "$base"
export AVARI_TEST_XRAY="$base/xray"
setpriv --reuid=65534 --regid=65534 --clear-groups --no-new-privs \
 ./xray-test -test.run '^TestXray(Direct|Sessions)$' -test.v -test.timeout 60s >/run/xray-result 2>&1
grep -q '^--- PASS: TestXrayDirect ' /run/xray-result
grep -q '^--- PASS: TestXraySessions ' /run/xray-result
if [[ -f /run/lab-seed/runtime ]]; then
 install -m 700 /run/lab-seed/runtime /root/runtime
 export AVARI_VLESS_VM=$(mktemp -d /run/avari-vless.XXXXXXXX)
 cd "$AVARI_VLESS_VM"
 chmod 711 .
 mkdir state
 install -d -o 65534 -g 65534 -m 700 events
 head -c 32 /dev/urandom >key
 head -c 32 /dev/urandom >identity
 sid=$(openssl rand -hex 8)
 setpriv --reuid=65534 --regid=65534 --clear-groups --no-new-privs \
  "$base/xray-test" -test.run '^TestVLESSPort$' -test.v -test.timeout 90s >/run/xray-result 2>&1 &
 client=$!
 for phase in start restart recover; do
  for i in {1..700}; do
   [[ -f events/$phase ]] && break
   kill -0 "$client"
   sleep .05
  done
  [[ -f events/$phase ]]
  if [[ $phase != start ]]; then
   kill -KILL "$pid"
   wait "$pid" || [[ $? == 137 ]]
   [[ -S s ]]
   # Require replacement of the stale socket before signaling readiness.
   previous=$(stat -c %i s)
  fi
  /root/runtime -owner owner -node-uid 65534 -state "$PWD/state" -vault-key "$PWD/key" -socket "$PWD/s" \
   -vless-key "$PWD/identity" -vless-short-id "$sid" -vless-sni synthetic.example.test \
   -vless-listen 127.0.0.1:24448 -vless-endpoint 127.0.0.1:24448 \
   -vless-target 127.0.0.1:24449 -vless-allow 127.0.0.1/32 &
  pid=$!
  for i in {1..100}; do
   kill -0 "$pid"
   if [[ -S s && $(stat -c %u s) == 65534 && $(stat -c %i s) != "${previous:-}" ]]; then break; fi
   sleep .05
  done
  [[ -S s && $(stat -c %u s) == 65534 && $(stat -c %i s) != "${previous:-}" ]]
  setpriv --reuid=65534 --regid=65534 --clear-groups touch "events/$phase.ok"
 done
 wait "$client"
 grep -q '^--- PASS: TestVLESSPort ' /run/xray-result
 kill "$pid"
 wait "$pid"
 printf '\nAVARI_DIRECT VLESS\n' >/dev/ttyAMA0
 exit 0
fi
printf '\nAVARI_DIRECT XRAY\n' >/dev/ttyAMA0
