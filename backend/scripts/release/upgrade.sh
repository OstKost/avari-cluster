#!/bin/sh
# Upgrade to a version pair accepted in compat.json using a verified bundle.
set -eu
SCRIPT_DIR=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
. "$SCRIPT_DIR/lib.sh"
from=""; to=""; bundle=""; compat=""; prefix="/usr/local/libexec/avari"; root="/"; dry_run=0; activate=0; no_systemd=0
while [ $# -gt 0 ]; do
  case "$1" in
    --from) from=${2:?}; shift 2 ;;
    --to) to=${2:?}; shift 2 ;;
    --bundle) bundle=${2:?}; shift 2 ;;
    --compat) compat=${2:?}; shift 2 ;;
    --prefix) prefix=${2:?}; shift 2 ;;
    --root) root=${2:?}; shift 2 ;;
    --dry-run) dry_run=1; shift ;;
    --activate) activate=1; shift ;;
    --no-systemd) no_systemd=1; shift ;;
    -h|--help) echo "usage: upgrade.sh --from V --to V --bundle DIR [--compat FILE] [--dry-run] [--activate] [--no-systemd]"; exit 0 ;;
    *) die "unknown argument: $1" ;;
  esac
done
[ -n "$from" ] && [ -n "$to" ] && [ -n "$bundle" ] || die "--from, --to and --bundle are required"
valid_version "$from" && valid_version "$to" || die "invalid version"
[ -n "$compat" ] || compat="$SCRIPT_DIR/../../packaging/release/compat.json"
[ -f "$compat" ] || die "missing compatibility matrix: $compat"
python3 - "$compat" "$from" "$to" <<'PY' || die "upgrade pair $from -> $to is not accepted"
import json,sys
m=json.load(open(sys.argv[1])); f,t=sys.argv[2],sys.argv[3]
for p in m.get("accepted_pairs",[]):
    if p.get("from")==f and p.get("to")==t and p.get("upgrade") in ("verified","verified-synthetic"):
        sys.exit(0)
sys.exit(1)
PY
set -- --version "$to" --bundle "$bundle" --prefix "$prefix" --root "$root"
[ "$dry_run" = 0 ] || set -- "$@" --dry-run
[ "$activate" = 0 ] || set -- "$@" --activate
[ "$no_systemd" = 0 ] || set -- "$@" --no-systemd
exec "$SCRIPT_DIR/deploy.sh" "$@"
