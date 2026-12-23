#!/bin/sh
# Read-only host qualification report for Ubuntu/Debian. Does not change the host.
set -eu

need() {
  command -v "$1" >/dev/null 2>&1 || { echo "MISSING command: $1"; }
}

echo "== OS =="
if [ -r /etc/os-release ]; then
  # shellcheck disable=SC1091
  . /etc/os-release
  echo "id=${ID:-unknown} version=${VERSION_ID:-unknown} name=${PRETTY_NAME:-unknown}"
else
  echo "id=unknown"
fi
uname -srm
if command -v systemctl >/dev/null 2>&1; then
  systemctl --version | head -n 1
fi

echo "== Required tools =="
for cmd in nft ip awg wg openssl tar sha256sum curl ss sqlite3; do
  if command -v "$cmd" >/dev/null 2>&1; then
    echo "OK $cmd: $(command -v "$cmd")"
  else
    echo "MISSING $cmd"
  fi
done

echo "== Kernel module =="
if command -v modinfo >/dev/null 2>&1; then
  modinfo amneziawg 2>/dev/null | sed -n '1,8p' || echo "no amneziawg modinfo"
fi
if command -v lsmod >/dev/null 2>&1; then
  lsmod | awk '$1 ~ /amneziawg|wireguard/ {print}' || true
fi
if command -v dkms >/dev/null 2>&1; then
  dkms status 2>/dev/null | sed -n '1,20p' || true
else
  echo "dkms not installed"
fi

echo "== Network tools =="
if command -v nft >/dev/null 2>&1; then
  if [ "$(id -u)" -eq 0 ]; then
    nft list ruleset >/dev/null 2>&1 && echo "nft ruleset readable" || echo "nft ruleset NOT readable"
  else
    echo "nft check skipped (not root)"
  fi
fi
if command -v ss >/dev/null 2>&1; then
  echo "-- listening TCP --"
  ss -lnt 2>/dev/null | sed -n '1,40p' || true
  echo "-- listening UDP --"
  ss -lnu 2>/dev/null | sed -n '1,40p' || true
fi

echo "== Systemd units =="
if command -v systemd-analyze >/dev/null 2>&1; then
  for unit in avari-node.service avari-runtime.service avari-collector.service avari-probe.service avari-auth.service; do
    if [ -f "/etc/systemd/system/$unit" ]; then
      systemd-analyze verify "/etc/systemd/system/$unit" >/dev/null 2>&1 && echo "OK $unit" || echo "CHECK $unit"
    else
      echo "ABSENT $unit"
    fi
  done
fi

echo "== Resources =="
free -m 2>/dev/null | sed -n '1,3p' || true
df -h / /var 2>/dev/null | sed -n '1,5p' || true

echo "== Notes =="
echo "This report is only a pre-check; PASS requires functional, reboot, upgrade/rollback and soak tests."
