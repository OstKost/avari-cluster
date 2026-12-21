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
