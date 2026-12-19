#!/bin/sh
set -eu
base=${1:?expected path to baseline api directory}
oasdiff breaking "$base/openapi.yaml" api/openapi.yaml --fail-on ERR
buf breaking api/proto --against "$base/proto"
