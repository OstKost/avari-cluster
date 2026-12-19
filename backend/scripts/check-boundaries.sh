#!/bin/sh
set -eu
cd "$(dirname "$0")/.."

# Inspect direct imports of production files in the current build.
imports=$(go list -f '{{range .Imports}}{{$.ImportPath}} {{.}}{{"\n"}}{{end}}' ./internal/node/...)
printf '%s\n' "$imports" | awk '
    $2 == "os/exec" || $2 ~ /\/internal\/lab\// {
        print $1 " must not import " $2
        failed = 1
    }
    $1 ~ /\/node\/(profiles|commands|ownerresult|runtime|coordination|trust)$/ &&
    $2 ~ /\/node\/(storage|transport)(\/|$)/ {
        print $1 " must not import adapter " $2
        failed = 1
    }
    END { exit failed }
'
