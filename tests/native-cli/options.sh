#!/usr/bin/env bash
# Lab-only parser proof without registry publication or Feature installation.
set -euo pipefail

repo=$(realpath "$(dirname "${BASH_SOURCE[0]}")/../..")
cd "$repo"
: "${FEATURE_OUTPUT:?Supply an absolute owned output directory}"
: "${FEATURE_OWNER:?Supply a unique resource owner}"
[[ -f /run/.containerenv && "$HOME" == /home/nonroot ]]
export DEVCORATOR_LIVE=1
driver=$(mktemp "$FEATURE_OUTPUT/native-options.test.XXXXXX")
go test -c -o "$driver" ./tests/native-cli
exec "$driver" -test.v -test.timeout=15m -test.run '^TestNativeOptions$' "$@"
