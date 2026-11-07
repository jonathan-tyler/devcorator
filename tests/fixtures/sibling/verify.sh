#!/usr/bin/env bash
set -euo pipefail

test "$(< workspace-marker)" = "${1:?Expected workspace marker}"
test "$(< /tmp/sibling-build-marker)" = sibling-image-built
printf 'sibling-command-ok\n'
