#!/bin/sh
# Collect non-secret diagnostics for deployment reports.
set -eu
prefix="/usr/local/libexec/avari"; root="/"; node_url=""; collector_url=""; api_token_file=""
while [ $# -gt 0 ]; do
  case "$1" in
    --prefix) prefix=${2:?}; shift 2 ;;
    --root) root=${2:?}; shift 2 ;;
    --node-url) node_url=${2:?}; shift 2 ;;
    --collector-url) collector_url=${2:?}; shift 2 ;;
    --api-token-file) api_token_file=${2:?}; shift 2 ;;
    -h|--help) echo "usage: diagnose.sh [--prefix DIR] [--root DIR] [--node-url URL] [--collector-url URL]"; exit 0 ;;
    *) echo "unknown argument: $1" >&2; exit 2 ;;
  esac
done
echo "== host =="
uname -srm
[ -r /etc/os-release ] && grep -E '^(PRETTY_NAME|VERSION_ID)=' /etc/os-release || true
echo "== deployment =="
if [ -L "$root$prefix/current" ]; then
  echo "current=$(readlink "$root$prefix/current")"
else
  echo "current=missing"
fi
if [ -d "$root$prefix/current" ]; then
  for b in avari-node avari-runtime avari-collector avari-probe; do
    if [ -f "$root$prefix/current/$b" ]; then
      h=$(sha256sum "$root$prefix/current/$b" 2>/dev/null | awk '{print $1}' || shasum -a 256 "$root$prefix/current/$b" 2>/dev/null | awk '{print $1}' || true)
      printf '%s_sha256=%s\n' "$b" "$h"
    fi
  done
fi
echo "== systemd =="
if command -v systemctl >/dev/null 2>&1; then
  for u in avari-runtime.service avari-node.service avari-collector.service avari-probe.service; do
    printf '%s active=%s enabled=%s\n' "$u" "$(systemctl is-active "$u" 2>/dev/null || true)" "$(systemctl is-enabled "$u" 2>/dev/null || true)"
  done
else
  echo "systemctl unavailable"
fi
echo "== config permissions =="
for f in /etc/avari-node/node.json /etc/avari-runtime/runtime.env /etc/avari-collector/collector.env /etc/avari-probe/probe.env; do
  [ -e "$f" ] && stat -c '%a %U:%G %n' "$f" 2>/dev/null || true
done
echo "== health =="
if [ -n "$node_url" ]; then
  curl -sS -o /dev/null -w 'node_live=%{http_code}\n' --max-time 5 "$node_url/live" || true
  curl -sS -o /dev/null -w 'node_healthz=%{http_code}\n' --max-time 5 "$node_url/healthz" || true
fi
if [ -n "$collector_url" ]; then
  curl -sS -o /dev/null -w 'collector_healthz=%{http_code}\n' --max-time 5 "$collector_url/healthz" || true
  if [ -n "$api_token_file" ] && [ -f "$api_token_file" ]; then
    token=$(tr -d '\r\n' < "$api_token_file")
    curl -sS -o /dev/null -w 'collector_status=%{http_code}\n' --max-time 5 -H "Authorization: Bearer $token" "$collector_url/api/v1/monitoring/status" || true
    unset token
  fi
fi
