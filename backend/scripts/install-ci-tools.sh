#!/bin/bash
set -euo pipefail
export GOBIN="$RUNNER_TEMP/avari-bin"
mkdir -p "$GOBIN"
echo "$GOBIN" >> "$GITHUB_PATH"
cd "$GOBIN"
fetch() {
  curl -fsSL --retry 3 "https://github.com/$1" -o "$2"
  echo "$3  $2" | sha256sum --check
}
fetch protocolbuffers/protobuf/releases/download/v29.3/protoc-29.3-linux-x86_64.zip protoc.zip 3e866620c5be27664f3d2fa2d656b5f3e09b5152b42f1bedbf427b333e90021a
unzip -jo protoc.zip bin/protoc
fetch bufbuild/buf/releases/download/v1.76.0/buf-Linux-x86_64 buf a5207dc47826c273d84ce310b803e802c44d5de7d00e999ab3f240905696a0b8
chmod +x buf protoc
fetch oasdiff/oasdiff/releases/download/v1.46.0/oasdiff_1.46.0_linux_amd64.tar.gz oas.tgz f426537c8798109d096d2b72e63b02bfcc1de03f3b732c215032b872f76b39c9
tar -xzf oas.tgz oasdiff
fetch gitleaks/gitleaks/releases/download/v8.30.1/gitleaks_8.30.1_linux_x64.tar.gz leaks.tgz 551f6fc83ea457d62a0d98237cbad105af8d557003051f41f3e7ca7b3f2470eb
tar -xzf leaks.tgz gitleaks
go install google.golang.org/protobuf/cmd/protoc-gen-go@v1.36.5
go install google.golang.org/grpc/cmd/protoc-gen-go-grpc@v1.5.1
