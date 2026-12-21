#!/bin/bash
set -Eeuo pipefail
[[ $(cat /var/lib/cloud/data/instance-id) =~ ^avari-[a-f0-9]{32}$ && $(uname -m) == aarch64 && -c /dev/ttyAMA0 ]] || exit 1
systemctl mask --runtime --now serial-getty@ttyAMA0.service
umask 077
exec >/run/avari-adapter.log 2>&1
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
install -D -m 755 /run/lab-seed/adapter-test /usr/local/libexec/avari-lab/adapter-test
base=$(mktemp -d /run/avari-adapter.XXXXXXXX)
chmod 711 "$base"
cd "$base"
mkdir state
install -d -o 65534 -g 65534 -m 700 events
head -c 32 /dev/urandom >key
if [[ -f /run/lab-seed/mieru ]]; then
 marker=MIERU
 owner=owner
 scenario=TestLiveRevocation
 export AVARI_MIERU_VM="$base"
 args=(-mieru-listen 127.0.0.1:24444 -mieru-endpoint 127.0.0.1:24444 -mieru-allow 127.0.0.1/32)
else
 marker=HY2
 owner=b
 scenario=TestHy2Lifecycle
 export AVARI_HY2_VM="$base"
 openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -nodes -days 1 \
 -subj /CN=hy2.test -addext subjectAltName=DNS:hy2.test -keyout tls.key -out cert.pem
 chmod 644 cert.pem
 args=(-hy2-listen 127.0.0.1:24443 -hy2-endpoint 127.0.0.1:24443 -hy2-name hy2.test \
  -hy2-allow 127.0.0.1/32 -hy2-cert "$base/cert.pem" -hy2-key "$base/tls.key")
fi
start(){
 /root/runtime -owner "$owner" -node-uid 65534 -state "$base/state" -vault-key "$base/key" -socket "$base/runtime.sock" "${args[@]}" &
 pid=$!
 for i in {1..100}; do
  kill -0 "$pid"
  # After SIGKILL the socket path survives. Probe as the Node user.
  if [[ -S runtime.sock && $(stat -c %u runtime.sock) == 65534 ]] &&
   setpriv --reuid=65534 --regid=65534 --clear-groups python3 -I -c '
import socket
with socket.socket(socket.AF_UNIX) as s:
    s.settimeout(1)
    s.connect("runtime.sock")'; then return; fi
  sleep .05
 done
 return 1
}
start
setpriv --reuid=65534 --regid=65534 --clear-groups \
 /usr/local/libexec/avari-lab/adapter-test -test.run "^$scenario\$" -test.timeout 75s >test.log 2>&1 &
client=$!
for i in {1..600}; do
 [[ -f events/restart ]] && break
 kill -0 "$client"
 sleep .05
done
[[ -f events/restart ]]
kill -KILL "$pid"
wait "$pid" || [[ $? == 137 ]]
pid=
[[ -S runtime.sock ]]
start
setpriv --reuid=65534 --regid=65534 --clear-groups touch events/restart.ok
wait "$client"
client=
kill "$pid"
wait "$pid"
pid=
printf '\nAVARI_DIRECT %s\n' "$marker" >/dev/ttyAMA0
