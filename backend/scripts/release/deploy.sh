#!/bin/sh
# Versioned deployment of Node, Gate/runtime, Collector and Probe from a
# verified SHA256SUMS bundle. Secrets are never passed in argv or logs.
set -eu
SCRIPT_DIR=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
. "$SCRIPT_DIR/lib.sh"

version=""
bundle=""
prefix="/usr/local/libexec/avari"
root="/"
dry_run=0
activate=0
no_systemd=0

while [ $# -gt 0 ]; do
  case "$1" in
    --version) version=${2:?}; shift 2 ;;
    --bundle) bundle=${2:?}; shift 2 ;;
    --prefix) prefix=${2:?}; shift 2 ;;
    --root) root=${2:?}; shift 2 ;;
    --dry-run) dry_run=1; shift ;;
    --activate) activate=1; shift ;;
    --no-systemd) no_systemd=1; shift ;;
    -h|--help) echo "usage: deploy.sh --version V --bundle DIR [--prefix DIR] [--root DIR] [--dry-run] [--activate] [--no-systemd]"; exit 0 ;;
    *) die "unknown argument: $1" ;;
  esac
done
[ -n "$version" ] || die "--version is required"
valid_version "$version" || die "invalid version: $version"
[ -n "$bundle" ] && [ -d "$bundle" ] || die "--bundle directory is required"
[ -f "$bundle/SHA256SUMS" ] || die "missing $bundle/SHA256SUMS"
case "$prefix" in /*) ;; *) die "--prefix must be absolute" ;; esac
case "$root" in /*) ;; *) die "--root must be absolute" ;; esac

required="avari-node avari-runtime avari-collector avari-probe"
optional="avari-auth avari-bot avari-backup avari-membership avari-cluster-updater"
for name in $required; do
  [ -f "$bundle/$name" ] || die "missing binary in bundle: $name"
done

# Verify every listed component and reject path traversal.
while read -r hash name; do
  [ -n "${hash:-}" ] || continue
  case "$hash" in \#*) continue ;; esac
  base=$(basename "$name")
  [ "$base" = "$name" ] || die "path traversal in SHA256SUMS: $name"
  case " $required $optional " in *" $name "*) ;; *) die "unexpected component in manifest: $name" ;; esac
  [ -f "$bundle/$name" ] || die "missing manifest file: $name"
  actual=$(sha256_file "$bundle/$name")
  [ "$actual" = "$hash" ] || die "sha256 mismatch for $name"
done < "$bundle/SHA256SUMS"
for name in $required; do
  grep -Eq "^[0-9a-fA-F]{64}[[:space:]]+$name$" "$bundle/SHA256SUMS" || die "required component missing from SHA256SUMS: $name"
done

release_dir="$root$prefix/releases/$version"
current_link="$root$prefix/current"
units_dir="$SCRIPT_DIR/../../packaging/systemd"
target_units="$root/etc/systemd/system"

if [ "$dry_run" = 1 ]; then
  log "DRY-RUN deploy version=$version bundle=$bundle release_dir=$release_dir"
  log "DRY-RUN link $current_link -> releases/$version"
  log "DRY-RUN install units avari-node.service avari-runtime.service avari-collector.service avari-probe.service"
  log "DRY-RUN activate services: $(configured_units "$root")"
  exit 0
fi

mkdir -p "$release_dir" "$target_units"
chmod 0755 "$root$prefix" "$root$prefix/releases" "$release_dir"
for name in $required $optional; do
  if [ -f "$bundle/$name" ] && grep -Eq "^[0-9a-fA-F]{64}[[:space:]]+$name$" "$bundle/SHA256SUMS"; then
    install -m 0755 "$bundle/$name" "$release_dir/$name"
  fi
done
printf '%s\n' "$version" > "$release_dir/VERSION"
# Replace the symlink itself (never follow a symlink-to-directory); the
# previous release directory is retained for rollback.
ln -sfn "releases/$version" "$current_link"
# Stable entry points used by the packaged systemd units; switching current
# atomically changes the version they execute.
for name in $required $optional; do
  if [ -f "$release_dir/$name" ]; then
    ln -sfn "current/$name" "$root$prefix/$name"
  fi
done
for unit in avari-node.service avari-runtime.service avari-collector.service avari-probe.service; do
  [ -f "$units_dir/$unit" ] || die "missing unit: $unit"
  install -m 0644 "$units_dir/$unit" "$target_units/$unit"
done
for unit in avari-cluster-updater.service avari-cluster-updater.timer; do
  if [ -f "$units_dir/$unit" ]; then
    install -m 0644 "$units_dir/$unit" "$target_units/$unit"
  fi
done
if grep -Eq "^[0-9a-fA-F]{64}[[:space:]]+avari-auth$" "$bundle/SHA256SUMS"; then
  [ -f "$units_dir/avari-auth.service" ] || die "missing unit: avari-auth.service"
  install -m 0644 "$units_dir/avari-auth.service" "$target_units/avari-auth.service"
fi
if grep -Eq "^[0-9a-fA-F]{64}[[:space:]]+avari-bot$" "$bundle/SHA256SUMS"; then
  [ -f "$units_dir/avari-bot.service" ] || die "missing unit: avari-bot.service"
  install -m 0644 "$units_dir/avari-bot.service" "$target_units/avari-bot.service"
fi
if [ "$activate" = 1 ]; then
  [ "$no_systemd" = 0 ] || die "--activate cannot be combined with --no-systemd"
  activate_units "$root"
fi
log "deployed version=$version release_dir=$release_dir"
