#!/bin/sh
# Validate deployment configuration files without printing secret values.
set -eu
SCRIPT_DIR=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
. "$SCRIPT_DIR/lib.sh"
node_config=""; runtime_env=""; collector_env=""; probe_env=""; node_role=""
while [ $# -gt 0 ]; do
  case "$1" in
    --node-config) node_config=${2:?}; shift 2 ;;
    --runtime-env) runtime_env=${2:?}; shift 2 ;;
    --collector-env) collector_env=${2:?}; shift 2 ;;
    --probe-env) probe_env=${2:?}; shift 2 ;;
    --node-role) node_role=${2:?}; shift 2 ;;
    -h|--help) echo "usage: check-config.sh [--node-config FILE] [--runtime-env FILE] [--collector-env FILE] [--probe-env FILE] [--node-role web-mirror,exit,...]"; exit 0 ;;
    *) die "unknown argument: $1" ;;
  esac
done
if [ -n "$node_role" ]; then
  old_ifs=$IFS
  IFS=,
  for role in $node_role; do
    case "$role" in
      web|web-lk|web-admin|web-mirror|exit|admin|collector|probe) ;;
      *) IFS=$old_ifs; die "unknown node role: $role" ;;
    esac
  done
  IFS=$old_ifs
fi
check_env() {
  f=$1; var=$2
  [ -f "$f" ] || die "missing config: $f"
  mode=$(stat -c '%a' "$f" 2>/dev/null || stat -f '%Lp' "$f")
  case "$mode" in *[0-9]|*[1-7]) ;; esac
  case "$mode" in
    *[1-7]) die "config must not be accessible by others: $f ($mode)" ;;
  esac
  grep -Eq "^${var}=" "$f" || die "missing $var in $f"
  ! grep -Eq "(BOT_TOKEN|PASSWORD|SECRET|PRIVATE KEY)" "$f" || die "secret literal is not allowed in $f; use a 0600 file reference"
}
if [ -n "$node_config" ]; then
  [ -f "$node_config" ] || die "missing node config"
  mode=$(stat -c '%a' "$node_config" 2>/dev/null || stat -f '%Lp' "$node_config")
  case "$mode" in *[1-7]) die "node config must not be accessible by others ($mode)" ;; esac
  if command -v python3 >/dev/null 2>&1; then
    python3 - "$node_config" <<'PY'
import json,sys
c=json.load(open(sys.argv[1]))
for k in ("Cluster","Node","DataDir","HTTPS","GRPC","Socket","Certificate","TLSKey","PeerCA","OperatorCA","OperatorCert","SigningKey","Root"):
    if k not in c: raise SystemExit("missing node config field: "+k)
for k in ("DataDir","Socket","Certificate","TLSKey","PeerCA","OperatorCA","OperatorCert","SigningKey"):
    if not isinstance(c[k],str) or not c[k].startswith("/"): raise SystemExit("path must be absolute: "+k)
PY
  else
    grep -q '"Cluster"' "$node_config" && grep -q '"Node"' "$node_config" && grep -q '"DataDir"' "$node_config" || die "node config missing required fields"
  fi
fi
check_runtime_roles() {
  f=$1
  [ -n "$node_role" ] || return 0
  case ",$node_role," in *,exit,*) ;; *) return 0 ;; esac
  args=$(grep -E '^AVARI_RUNTIME_ARGS=' "$f" | head -n 1 || true)
  case " $args " in
    *' -mieru-listen '*) ;;
    *) return 0 ;;
  esac
  # A Mieru Exit listener must expose service-auth; a mirror/web role does
  # not exclude Exit configuration and must not skip this requirement.
  case " $args " in
    *' -mieru-service-auth-file '*) ;;
    *) die "Exit with Mieru requires -mieru-service-auth-file in $f" ;;
  esac
}
[ -z "$runtime_env" ] || { check_env "$runtime_env" AVARI_RUNTIME_ARGS; check_runtime_roles "$runtime_env"; }
[ -z "$collector_env" ] || check_env "$collector_env" AVARI_COLLECTOR_ARGS
[ -z "$probe_env" ] || check_env "$probe_env" AVARI_PROBE_ARGS
log "config check passed"
