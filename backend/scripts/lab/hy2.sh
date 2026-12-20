#!/bin/bash
set -Eeuo pipefail
[[ $(cat /var/lib/cloud/data/instance-id) =~ ^avari-[a-f0-9]{32}$ && $(uname -m) == aarch64 && -c /dev/ttyAMA0 ]] || exit 1
systemctl mask --runtime --now serial-getty@ttyAMA0.service
umask 077
exec >/run/avari-hy2.log 2>&1
pid=
client=
finish(){
 trap - EXIT
 if [[ $1 != 0 ]]; then printf '\nAVARI_DIRECT FAILED %d\n' "$2" >/dev/ttyAMA0; fi
 for child in "$client" "$pid"; do
  if [[ -n $child ]]; then kill "$child" 2>/dev/null || true; fi
 done
 systemctl --no-block poweroff
}
trap 'finish "$?" "${failed:-$LINENO}"' EXIT
trap 'failed=$LINENO' ERR
mkdir /run/lab-seed
mount -t iso9660 -o ro,nosuid,nodev,noexec /dev/disk/by-label/cidata /run/lab-seed
install -m 700 /run/lab-seed/runtime /root/runtime
install -D -m 755 /run/lab-seed/hytest /usr/local/libexec/avari-lab/hytest
base=$(mktemp -d /run/avari-hy2.XXXXXXXX)
chmod 711 "$base"
cd "$base"
mkdir state
install -d -o 65534 -g 65534 -m 700 events
head -c 32 /dev/urandom >key
openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -nodes -days 1 \
 -subj /CN=hy2.test -addext subjectAltName=DNS:hy2.test -keyout tls.key -out cert.pem
chmod 644 cert.pem
start(){
 /root/runtime -owner b -node-uid 65534 -state "$base/state" -vault-key "$base/key" -socket "$base/runtime.sock" \
  -hy2-listen 127.0.0.1:24443 -hy2-endpoint 127.0.0.1:24443 -hy2-name hy2.test \
  -hy2-allow 127.0.0.1/32 -hy2-cert "$base/cert.pem" -hy2-key "$base/tls.key" &
 pid=$!
 for i in {1..100}; do
  kill -0 "$pid"
  if [[ -S runtime.sock && $(stat -c %u runtime.sock) == 65534 ]]; then return; fi
  sleep .05
 done
 return 1
}
start
AVARI_HY2_VM="$base" setpriv --reuid=65534 --regid=65534 --clear-groups \
 /usr/local/libexec/avari-lab/hytest -test.run '^TestHy2Lifecycle$' -test.timeout 75s >test.log 2>&1 &
client=$!
for i in {1..600}; do
 [[ -f events/restart ]] && break
 kill -0 "$client"
 sleep .05
done
[[ -f events/restart ]]
kill "$pid"
wait "$pid"
pid=
[[ ! -e runtime.sock ]]
start
setpriv --reuid=65534 --regid=65534 --clear-groups touch events/restart.ok
wait "$client"
client=
kill "$pid"
wait "$pid"
pid=
printf '\nAVARI_DIRECT HY2\n' >/dev/ttyAMA0
