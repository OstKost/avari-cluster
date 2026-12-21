#!/bin/sh
# POC-006 measurement helper: availability and failover recovery. Output is
# JSON without secrets; real measurements are recorded in release evidence.
set -eu
target=""; duration=60; interval=1; out=""; failover_cmd=""; recover_url=""; recover_timeout=60
while [ $# -gt 0 ]; do
  case "$1" in
    --target-url) target=${2:?}; shift 2 ;;
    --duration) duration=${2:?}; shift 2 ;;
    --interval) interval=${2:?}; shift 2 ;;
    --out) out=${2:?}; shift 2 ;;
    --failover-command) failover_cmd=${2:?}; shift 2 ;;
    --recover-url) recover_url=${2:?}; shift 2 ;;
    --recover-timeout) recover_timeout=${2:?}; shift 2 ;;
    -h|--help) echo "usage: measure.sh --target-url URL --duration SEC [--out FILE] [--failover-command CMD --recover-url URL]"; exit 0 ;;
    *) echo "unknown argument: $1" >&2; exit 2 ;;
  esac
done
[ -n "$target" ] || { echo "--target-url required" >&2; exit 2; }
ok=0; total=0; lat_sum=0; lat_max=0; start=$(date +%s); end=$((start + duration))
while [ "$(date +%s)" -lt "$end" ]; do
  total=$((total + 1))
  res=$(curl -sS -o /dev/null -w '%{http_code} %{time_total}' --max-time 5 "$target" 2>/dev/null || echo "000 0")
  code=$(printf '%s' "$res" | awk '{print $1}')
  t=$(printf '%s' "$res" | awk '{print $2}')
  if [ "$code" -ge 200 ] && [ "$code" -lt 400 ]; then ok=$((ok + 1)); fi
  ms=$(awk -v t="$t" 'BEGIN { printf "%d", t*1000 }')
  lat_sum=$((lat_sum + ms)); [ "$ms" -gt "$lat_max" ] && lat_max=$ms
  sleep "$interval"
done
failover_s=""
if [ -n "$failover_cmd" ] && [ -n "$recover_url" ]; then
  sh -c "$failover_cmd"
  fstart=$(date +%s)
  recovered=0
  while [ $(( $(date +%s) - fstart )) -lt "$recover_timeout" ]; do
    code=$(curl -sS -o /dev/null -w '%{http_code}' --max-time 2 "$recover_url" 2>/dev/null || echo 000)
    if [ "$code" -ge 200 ] && [ "$code" -lt 400 ]; then recovered=1; break; fi
    sleep 1
  done
  [ "$recovered" = 1 ] && failover_s=$(( $(date +%s) - fstart ))
fi
avail=$(awk -v o="$ok" -v t="$total" 'BEGIN { if (t==0) print "0.0"; else printf "%.2f", o*100/t }')
avg=$(awk -v s="$lat_sum" -v t="$total" 'BEGIN { if (t==0) print 0; else printf "%.1f", s/t }')
json=$(printf '{"target":"%s","samples":%d,"ok":%d,"availability_percent":%s,"latency_avg_ms":%s,"latency_max_ms":%d,"failover_seconds":%s}' "$target" "$total" "$ok" "$avail" "$avg" "$lat_max" "${failover_s:-null}")
if [ -n "$out" ]; then printf '%s\n' "$json" > "$out"; fi
printf '%s\n' "$json"
