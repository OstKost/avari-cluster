#!/bin/bash
# Build a versioned flat release bundle archive for one Linux architecture.
# The archive contains the allowed component binaries and SHA256SUMS.
set -Eeuo pipefail
version=""; arch=""; out=""
while [ "$#" -gt 0 ]; do
  case "$1" in
    --version) version=${2:?}; shift 2 ;;
    --arch) arch=${2:?}; shift 2 ;;
    --out) out=${2:?}; shift 2 ;;
    -h|--help)
      echo "usage: build-bundle.sh --version V --arch amd64|arm64 --out DIR"
      exit 0
      ;;
    *) echo "unknown argument: $1" >&2; exit 2 ;;
  esac
done
if [ -z "$version" ] || [ -z "$arch" ] || [ -z "$out" ]; then
  echo "--version, --arch and --out are required" >&2
  exit 2
fi
if ! printf '%s' "$version" | grep -Eq '^[0-9]+\.[0-9]+\.[0-9]+([.-][A-Za-z0-9]+)*$'; then
  echo "invalid version: $version" >&2
  exit 2
fi
case "$arch" in
  amd64|arm64) ;;
  *) echo "unsupported arch: $arch" >&2; exit 2 ;;
esac
repo=$(cd "$(dirname "$0")/../../.." && pwd)
mkdir -p "$out"
out=$(cd "$out" && pwd)
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
bundle="$tmp/avari-$version-linux-$arch"
mkdir -p "$bundle"
export CGO_ENABLED=0 GOOS=linux GOARCH="$arch"
cd "$repo/backend"
for b in avari-node avari-runtime avari-collector avari-probe avari-auth avari-bot avari-backup avari-membership; do
  go build -trimpath -buildvcs=false -o "$bundle/$b" "./cmd/$b"
done
go build -trimpath -buildvcs=false -ldflags "-s -w -X main.version=$version" \
  -o "$bundle/avari-cluster-updater" ./cmd/avari-cluster-updater
(
  cd "$bundle"
  sha256sum avari-node avari-runtime avari-collector avari-probe \
    avari-auth avari-bot avari-backup avari-membership avari-cluster-updater > SHA256SUMS
)
archive="$out/avari-$version-linux-$arch.tar.gz"
files=(
  SHA256SUMS avari-node avari-runtime avari-collector avari-probe
  avari-auth avari-bot avari-backup avari-membership avari-cluster-updater
)
python3 - "$bundle" "$archive" "${files[@]}" <<'PY'
import gzip, os, sys, tarfile
bundle, archive, *files = sys.argv[1:]
with open(archive, "wb") as raw:
    with gzip.GzipFile(fileobj=raw, mode="wb", mtime=0) as gz:
        with tarfile.open(fileobj=gz, mode="w") as tf:
            for name in files:
                path = os.path.join(bundle, name)
                info = tf.gettarinfo(path, arcname=name)
                info.uid = info.gid = 0
                info.uname = info.gname = ""
                info.mtime = 0
                info.mode = 0o644 if name == "SHA256SUMS" else 0o755
                with open(path, "rb") as f:
                    tf.addfile(info, f)
PY
printf '%s\n' "$archive"
