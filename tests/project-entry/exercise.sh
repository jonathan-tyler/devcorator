#!/usr/bin/env bash
# Container-only: build independently before exercising the published project route.
set -euo pipefail

: "${FEATURE_OUTPUT:?Run through the host verifier}"
: "${FEATURE_OWNER:?Supply an exclusive fixture owner}"
[[ -f /run/.containerenv && $(id -u) != 0 && "$HOME" == /home/nonroot ]]
printf '[]\n' > "$FEATURE_OUTPUT/development-subjects.json"
exec 9< /run/dev-coordination.lock
flock -w 60 -E 73 9
export DEV_UID DEV_GID
DEV_UID=$(id -u)
DEV_GID=$(id -g)
export NATIVE_CHECK_BINARY=$FEATURE_OUTPUT/devcorator
go build -o "$NATIVE_CHECK_BINARY" ./cmd/devcorator
go version -m "$NATIVE_CHECK_BINARY" > "$FEATURE_OUTPUT/bootstrap-build.txt"
sha256sum "$NATIVE_CHECK_BINARY" > "$FEATURE_OUTPUT/bootstrap-digest.txt"
dev-environment-check
shellcheck -x tests/project-entry/*.sh tests/project-entry/host/*.sh \
  tests/project-entry/features/*/install.sh tests/project-entry/features/tools/project-tool
env -u DEVCORATOR_LIVE bash tests/container-checks.sh
export DEVCORATOR_LIVE=1
driver=$FEATURE_OUTPUT/project-entry-test
go test -c -o "$driver" ./tests/project-entry
"$driver" -test.v -test.timeout=35m "$@"
bash tests/native-cli/exercise.sh -test.run '^TestNativeCLI/(Forwarding|CommandEffects)$'
