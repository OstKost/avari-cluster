#!/bin/sh
set -eu

die() { printf 'error: %s\n' "$*" >&2; exit 1; }
log() { printf '%s\n' "$*" >&2; }

sha256_file() {
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$1" | awk '{print $1}'
  elif command -v shasum >/dev/null 2>&1; then
    shasum -a 256 "$1" | awk '{print $1}'
  else
    die "sha256sum or shasum is required"
  fi
}

valid_version() {
  printf '%s' "$1" | grep -Eq '^[0-9]+\.[0-9]+\.[0-9]+([.-][A-Za-z0-9]+)*$'
}

# Role-aware activation: core runtime/node are always present, while optional
# monitoring units are enabled/restarted only when their configuration exists
# under the target root (no dummy drop-in markers required).
configured_units() {
  target_root=$1
  units="avari-runtime.service avari-node.service"
  [ -f "$target_root/etc/avari-collector/collector.env" ] && units="$units avari-collector.service"
  [ -f "$target_root/etc/avari-probe/probe.env" ] && units="$units avari-probe.service"
  printf '%s\n' "$units"
}

activate_units() {
  target_root=$1
  units=$(configured_units "$target_root")
  command -v systemctl >/dev/null 2>&1 || die "systemctl not available"
  log "activating services: $units"
  systemctl daemon-reload
  # shellcheck disable=SC2086
  systemctl enable $units
  # shellcheck disable=SC2086
  systemctl restart $units
}

check_private_file() {
  f=$1
  [ -f "$f" ] || die "missing file: $f"
  mode=$(stat -c '%a' "$f" 2>/dev/null || stat -f '%Lp' "$f")
  case "$mode" in
    *[1-7][0-9]|*[1-7]) die "file must not be writable by group/other: $f ($mode)" ;;
  esac
  case "$mode" in
    *[1-7]) die "file must not be accessible by others: $f ($mode)" ;;
  esac
}
