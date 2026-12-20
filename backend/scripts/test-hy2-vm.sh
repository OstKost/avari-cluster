#!/bin/bash
# Run only in a fresh disposable Linux VM.
set -euo pipefail
umask 077
[[ ${AVARI_DISPOSABLE_VM:-} == yes && $EUID == 0 ]] || exit 2
base=$(mktemp -d /run/avari-hy2.XXXXXXXX)
pid=
test_pid=
cleanup(){
 for child in "$test_pid" "$pid";do
  if [[ -n $child ]];then kill "$child" 2>/dev/null || true;wait "$child" || true;fi
 done
 rm -rf "$base"
}
trap cleanup EXIT
mkdir "$base/state" "$base/events"
chmod 711 "$base"
chown 65534:65534 "$base/events"
head -c 32 /dev/urandom >"$base/key"
openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -nodes -days 1 -subj /CN=hy2.test -addext subjectAltName=DNS:hy2.test -keyout "$base/key.pem" -out "$base/cert.pem"
chmod 644 "$base/cert.pem"
start(){
 ./avari-runtime -owner b -node-uid 65534 -state "$base/state" -socket "$base/runtime.sock" -vault-key "$base/key" -hy2-listen 127.0.0.1:24443 -hy2-endpoint 127.0.0.1:24443 -hy2-name hy2.test -hy2-cert "$base/cert.pem" -hy2-key "$base/key.pem" -hy2-allow 127.0.0.1/32 &
 pid=$!
 for i in {1..100};do
  kill -0 "$pid"
  if [[ -S "$base/runtime.sock" ]];then return;fi
  sleep .05
 done
 exit 1
}
start
setpriv --reuid=65534 --regid=65534 --clear-groups env AVARI_HY2_VM="$base" ./hy2.test -test.run '^TestHy2Lifecycle$' -test.v -test.timeout 45s &
test_pid=$!
while [[ ! -f "$base/events/restart" ]];do kill -0 "$test_pid"; sleep .1;done
kill -KILL "$pid"
wait "$pid" || true
pid=
rm "$base/runtime.sock"
start
touch "$base/events/restart.ok"
wait "$test_pid"
test_pid=
setpriv --reuid=65534 --regid=65534 --clear-groups env AVARI_VM_SOCKET="$base/runtime.sock" AVARI_HY2_CA="$base/cert.pem" AVARI_VM_BIN="$PWD" ./node.test -test.run '^TestHy2OwnerVM$' -test.v -test.timeout 60s
