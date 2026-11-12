#!/usr/bin/env bash
# Lab-only Go scenario entry; HTTPS registry and lab bootstrap stay on the physical host.
set -euo pipefail

: "${FEATURE_REGISTRY:?Run through with-registry.sh}"
: "${FEATURE_CA:?Run through with-registry.sh}"
: "${FEATURE_OUTPUT:?Run through with-registry.sh}"
[[ -f /run/.containerenv && "$HOME" == /home/nonroot ]]
export DEVCORATOR_LIVE=1
driver=$(mktemp "$FEATURE_OUTPUT/publication-test.XXXXXX")
go test -c -o "$driver" ./tests/publication
exec "$driver" -test.v -test.timeout=30m "$@"
