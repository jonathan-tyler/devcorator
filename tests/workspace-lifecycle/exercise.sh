#!/usr/bin/env bash
# Lab-only entry; the caller serializes engine work and owns development-lab shutdown.
set -euo pipefail

repo=$(realpath "$(dirname "${BASH_SOURCE[0]}")/../..")
cd "$repo"
: "${LIFECYCLE_OUTPUT:?Supply a new absolute output directory beneath tests/output}"
: "${LIFECYCLE_OWNER:?Supply a unique resource owner}"
[[ -f /run/.containerenv && "$HOME" == /home/nonroot ]]
export DEVCORATOR_LIVE=1
driver=$(mktemp "${LIFECYCLE_OUTPUT}.test.XXXXXX")
go test -c -o "$driver" ./tests/workspace-lifecycle
exec "$driver" -test.v -test.timeout=15m "$@"
