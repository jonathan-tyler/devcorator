#!/usr/bin/env bash
# Container-only: run cooperating Go commands; the host releases both active tests.
set -euo pipefail
test -f /run/.containerenv
test "$(id -u)" -ne 0
export GOPROXY="file://$PWD/proxy" GOSUMDB=off CGO_ENABLED=0
printf 'consumer-start %s\n' "$(date -u +%FT%T.%NZ)"
go mod download -json all
go build -o result .
[[ $(./result) == shared-cache-ok ]]
go test -count=1 -v .
go list -export -f '{{.Export}}' "$CACHE_TEST_MODULE" > export-path.txt
sha256sum "$(< export-path.txt)" > export-sha256.txt
printf 'consumer-finish %s\n' "$(date -u +%FT%T.%NZ)"
