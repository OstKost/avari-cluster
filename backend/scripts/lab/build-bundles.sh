#!/bin/bash
# Build Linux arm64 release bundles for E08-S04 from a baseline git ref and
# the current checkout. Binaries stay in the chosen output directory and are
# never committed.
set -Eeuo pipefail
baseline_ref=${1:-1b1a71c}
out=${2:-/private/tmp/avari-bundles}
repo=$(cd "$(dirname "$0")/../../.." && pwd)
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
mkdir -p "$out/rc0" "$out/rc1"
git -C "$repo" archive "$baseline_ref" backend | tar -x -C "$tmp"
export CGO_ENABLED=0 GOOS=linux GOARCH=arm64
(
 cd "$tmp/backend"
 for b in avari-node avari-runtime avari-backup avari-membership; do
  go build -o "$out/rc0/$b" "./cmd/$b"
 done
 go test -c -o "$out/rc0/replay" ./cmd/avari-node
)
(
 cd "$repo/backend"
 for b in avari-node avari-runtime avari-collector avari-probe avari-auth avari-bot avari-backup avari-membership; do
  go build -o "$out/rc1/$b" "./cmd/$b"
 done
 go test -c -o "$out/rc1/replay" ./cmd/avari-node
)
# Baseline 1b1a71c predates E06/E07 binaries; keep Node/runtime/backup/
# membership from baseline and supply the missing collector/probe/auth from
# the current build (documented in E08-S04 evidence).
for b in avari-collector avari-probe avari-auth avari-bot; do cp "$out/rc1/$b" "$out/rc0/$b"; done
for dir in rc0 rc1; do
 (
  cd "$out/$dir"
  sha256sum avari-node avari-runtime avari-collector avari-probe avari-auth avari-bot avari-backup avari-membership >SHA256SUMS
 )
done
printf 'built rc0 (baseline %s) and rc1 in %s\n' "$baseline_ref" "$out"
