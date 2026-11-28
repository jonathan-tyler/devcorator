#!/usr/bin/env bash
# Compare native and wrapped project builds in a prepared rootless development lab.
set -euo pipefail

repo=$(realpath "$(dirname "${BASH_SOURCE[0]}")/../..")
cd "$repo"
: "${FEATURE_OUTPUT:?Supply an absolute owned output directory}"
: "${FEATURE_OWNER:?Supply a unique resource owner}"
[[ -f /run/.containerenv && "$HOME" == /home/nonroot ]]

export DEVCORATOR_LIVE=1
driver=$(mktemp "$FEATURE_OUTPUT/build-inputs.test.XXXXXX")
go test -c -o "$driver" ./tests/native-cli
exec "$driver" -test.v -test.timeout=15m -test.run '^TestBuildInputBoundaries$' "$@"
