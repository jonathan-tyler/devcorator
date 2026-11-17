#!/usr/bin/env bash
# Lab-only entry; the caller owns the engine scheduling slot through lab shutdown.
set -euo pipefail

repo=$(realpath "$(dirname "${BASH_SOURCE[0]}")/../..")
cd "$repo"
: "${FEATURE_OUTPUT:?Use the disposable HTTPS registry host fixture}"
: "${FEATURE_OWNER:?Supply a unique resource owner}"
[[ -f /run/.containerenv && "$HOME" == /home/nonroot ]]
export DEVCORATOR_LIVE=1
driver=$(mktemp "$FEATURE_OUTPUT/native-cli.test.XXXXXX")
go test -c -o "$driver" ./tests/native-cli
exec "$driver" -test.v -test.timeout=45m "$@"
