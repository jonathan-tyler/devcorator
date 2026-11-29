#!/usr/bin/env bash
# Lab-only entry: compile then replace the shell so Go owns scenarios and signal cleanup.
set -euo pipefail

repo=$(realpath "$(dirname "${BASH_SOURCE[0]}")/../..")
cd "$repo"
: "${OVERLAY_PROFILE_PROOF_DIR:?Select an exclusively owned output directory}"
: "${TEST_RUN_PREFIX:?Supply a unique resource prefix}"
[[ -f /run/.containerenv && "$HOME" == /home/nonroot ]]
export DEVCORATOR_LIVE=1
driver=$(mktemp "${OVERLAY_PROFILE_PROOF_DIR}.test.XXXXXX")
go test -c -o "$driver" ./tests/profile-runtime
exec "$driver" -test.v -test.timeout=20m "$@"
