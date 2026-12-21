#!/bin/sh
set -eu

cd "$(dirname "$0")/.."
[ "$(protoc --version)" = 'libprotoc 29.3' ]
[ "$(protoc-gen-go --version)" = 'protoc-gen-go v1.36.5' ]
[ "$(protoc-gen-go-grpc --version)" = 'protoc-gen-go-grpc 1.5.1' ]

tmp_dir=$(mktemp -d)
trap 'rm -rf "$tmp_dir"' EXIT HUP INT TERM
protoc -I api/proto \
  --go_out="$tmp_dir" --go_opt=module=github.com/OstKost/avari-cluster/backend \
  --go-grpc_out="$tmp_dir" --go-grpc_opt=module=github.com/OstKost/avari-cluster/backend \
  api/proto/avari/cluster/v1/trust.proto \
  api/proto/avari/cluster/v1/usage.proto
cmp gen/cluster/v1/trust.pb.go "$tmp_dir/gen/cluster/v1/trust.pb.go"
cmp gen/cluster/v1/trust_grpc.pb.go "$tmp_dir/gen/cluster/v1/trust_grpc.pb.go"
cmp gen/cluster/v1/usage.pb.go "$tmp_dir/gen/cluster/v1/usage.pb.go"
cmp gen/cluster/v1/usage_grpc.pb.go "$tmp_dir/gen/cluster/v1/usage_grpc.pb.go"
