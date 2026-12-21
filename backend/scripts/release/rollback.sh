#!/bin/sh
# Switch to a previously deployed version only if the pair is accepted in the
# compatibility matrix. Database recovery from backup is a separate runbook step.
set -eu
SCRIPT_DIR=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
. "$SCRIPT_DIR/lib.sh"

from=""; to=""; prefix="/usr/local/libexec/avari"; root="/"; dry_run=0; activate=0; no_systemd=0
while [ $# -gt 0 ]; do
  case "$1" in
    --from) from=${2:?}; shift 2 ;;
    --to) to=${2:?}; shift 2 ;;
    --prefix) prefix=${2:?}; shift 2 ;;
    --root) root=${2:?}; shift 2 ;;
    --dry-run) dry_run=1; shift ;;
    --activate) activate=1; shift ;;
    --no-systemd) no_systemd=1; shift ;;
    -h|--help) echo "usage: rollback.sh --from V --to V [--prefix DIR] [--root DIR] [--dry-run] [--activate] [--no-systemd]"; exit 0 ;;
    *) die "unknown argument: $1" ;;
  esac
done
[ -n "$from" ] && [ -n "$to" ] || die "--from and --to are required"
valid_version "$from" && valid_version "$to" || die "invalid version"
compat="$SCRIPT_DIR/../../packaging/release/compat.json"
[ -f "$compat" ] || die "missing compatibility matrix: $compat"
python3 - "$compat" "$from" "$to" <<'PY' || die "rollback pair $from -> $to is not accepted"
import json,sys
m=json.load(open(sys.argv[1])); f,t=sys.argv[2],sys.argv[3]
for p in m.get("accepted_pairs",[]):
    if p.get("from")==f and p.get("to")==t and p.get("rollback") in ("verified","verified-synthetic"):
        sys.exit(0)
sys.exit(1)
PY
release_dir="$root$prefix/releases/$to"
[ -d "$release_dir" ] || die "target release is not installed: $to"
if [ "$dry_run" = 1 ]; then
  log "DRY-RUN rollback $from -> $to target=$release_dir"
  exit 0
fi
ln -sfn "releases/$to" "$root$prefix/current.tmp"
mv -f "$root$prefix/current.tmp" "$root$prefix/current"
if [ "$activate" = 1 ]; then
  [ "$no_systemd" = 0 ] || die "--activate cannot be combined with --no-systemd"
  systemctl daemon-reload
  systemctl restart avari-runtime.service avari-node.service avari-collector.service avari-probe.service
fi
log "rolled back $from -> $to; verify state with diagnose.sh/smoke.sh and avari-node -verify-runtime"
