#!/usr/bin/env bash
# Physical-host orchestration only; Go checks and Feature production run in the development lab.
set -euo pipefail

repo=$(realpath "$(dirname "${BASH_SOURCE[0]}")/../..")
cd "$repo"
mkdir -p tests/output
run=$(mktemp -d "$repo/tests/output/${TEST_RUN_PREFIX:-devcorator}-verification.XXXXXX")
export NATIVE_CHECK_BINARY=$run/devcorator

bash .devcontainer/tests/host/verify.sh | tee "$run/environment.log"
bash tests/publication/host/with-registry.sh bash tests/lab-checks.sh | tee "$run/lab.log"
PROFILE_BINARY="$NATIVE_CHECK_BINARY" PROFILE_PROOF_DIR="$run/physical-host" \
  bash tests/profile-runtime/host/verify.sh | tee "$run/physical-host.log"
printf 'Verification output: %s\n' "$run"
