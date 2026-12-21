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
   grep -Eo '(core_test|xray_test)\.go:[0-9]+|^--- FAIL: TestXray(Direct|Sessions)|^panic: runtime error' /run/xray-result | head -6 >/dev/ttyAMA0 || true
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
printf '\nAVARI_DIRECT XRAY\n' >/dev/ttyAMA0
