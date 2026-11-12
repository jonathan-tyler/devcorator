#!/usr/bin/env bash
# Lab-only entry; Go owns publication, cache, lifecycle, auth and runtime assertions.
set -euo pipefail

: "${FEATURE_OUTPUT:?Run through with-registry.sh}"
: "${FEATURE_OWNER:?Supply an exclusive fixture owner}"
[[ -f /run/.containerenv && "$HOME" == /home/nonroot ]]
export DEVCORATOR_LIVE=1
driver=$(mktemp "$FEATURE_OUTPUT/assembled-agent-test.XXXXXX")
go test -c -o "$driver" ./tests/assembled-agent
exec "$driver" -test.v -test.timeout=45m "$@"
