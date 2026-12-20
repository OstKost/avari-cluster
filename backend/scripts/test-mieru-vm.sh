#!/bin/bash
set -euo pipefail
umask 077
[[ ${AVARI_DISPOSABLE_VM:-} == yes && $EUID == 0 ]] || exit 2
base=$(mktemp -d /run/avari-mieru.XXXXXXXX)
cleanup(){
 if [[ -n ${pid:-} ]]; then
  kill "$pid" 2>/dev/null || true
  wait "$pid" || true
 fi
 rm -rf "$base"
}
trap cleanup EXIT
mkdir "$base/state"
chmod 711 "$base"
head -c 32 /dev/urandom >"$base/key"
./avari-runtime -owner b -node-uid 65534 -state "$base/state" -socket "$base/runtime.sock" -vault-key "$base/key" -mieru-listen 127.0.0.1:24444 -mieru-endpoint 127.0.0.1:24444 -mieru-allow 127.0.0.1/32 &
pid=$!
for i in {1..100}; do
 kill -0 "$pid"
 if [[ -S "$base/runtime.sock" ]];then break;fi
 sleep .05
done
[[ -S "$base/runtime.sock" ]]
setpriv --reuid=65534 --regid=65534 --clear-groups env AVARI_VM_SOCKET="$base/runtime.sock" AVARI_VM_BIN="$PWD" ./node.test -test.run '^TestMieruOwnerVM$' -test.v -test.timeout 75s
