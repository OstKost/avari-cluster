#!/bin/sh
# Smoke checks for Node/Gate, Collector and Probe endpoints. No secret values
# are printed. Operator mTLS files are passed by path.
set -eu
node_url=""; collector_url=""; ca=""; cert=""; key=""; api_token_file=""; probe_id=""; probe_token_file=""
while [ $# -gt 0 ]; do
  case "$1" in
    --node-url) node_url=${2:?}; shift 2 ;;
    --collector-url) collector_url=${2:?}; shift 2 ;;
    --ca) ca=${2:?}; shift 2 ;;
    --cert) cert=${2:?}; shift 2 ;;
    --key) key=${2:?}; shift 2 ;;
    --api-token-file) api_token_file=${2:?}; shift 2 ;;
    --probe-id) probe_id=${2:?}; shift 2 ;;
    --probe-token-file) probe_token_file=${2:?}; shift 2 ;;
    -h|--help) echo "usage: smoke.sh --node-url URL [--ca FILE --cert FILE --key FILE] --collector-url URL --api-token-file FILE"; exit 0 ;;
    *) die "unknown argument: $1" ;;
  esac
done
curl_get() {
  url=$1; expect=$2; shift 2
  code=$(curl -sS -o /dev/null -w '%{http_code}' --max-time 5 "$@" "$url") || { echo "FAIL $url curl error" >&2; exit 1; }
  [ "$code" = "$expect" ] || { echo "FAIL $url status=$code expected=$expect" >&2; exit 1; }
  echo "PASS $url status=$code"
}
if [ -n "$node_url" ]; then
  tls=""
  if [ -n "$ca" ] && [ -n "$cert" ] && [ -n "$key" ]; then tls="--cacert $ca --cert $cert --key $key"; fi
  # shellcheck disable=SC2086
  curl_get "$node_url/live" 204 $tls
  # Public read-only readiness for Probe/nginx; no operator certificate needed.
  curl_get "$node_url/healthz" 204
  # shellcheck disable=SC2086
  curl_get "$node_url/ready" 204 $tls
  # shellcheck disable=SC2086
  curl_get "$node_url/ready/runtime" 204 $tls
  # shellcheck disable=SC2086
  curl_get "$node_url/api/v1/node" 200 $tls
fi
if [ -n "$collector_url" ]; then
  curl_get "$collector_url/healthz" 204
  curl_get "$collector_url/readyz" 204
  if [ -n "$api_token_file" ]; then
    [ -f "$api_token_file" ] || die "missing api token file"
    token=$(tr -d '\r\n' < "$api_token_file")
    code=$(curl -sS -o /dev/null -w '%{http_code}' --max-time 5 -H "Authorization: Bearer $token" "$collector_url/api/v1/monitoring/status") || die "collector status request failed"
    [ "$code" = 200 ] || die "collector status=$code"
    echo "PASS $collector_url/api/v1/monitoring/status status=200"
    unset token
  fi
fi
[ -n "$node_url" ] || [ -n "$collector_url" ] || die "at least one target URL is required"
