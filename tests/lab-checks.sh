#!/usr/bin/env bash
# Development-lab-only checks of components and native/Feature interactions with target siblings.
set -euo pipefail

[[ -f /run/.containerenv && "$HOME" == /home/nonroot ]]
bash tests/container-checks.sh

mapfile -d '' scripts < <(git ls-files -z -- '*.sh' components/profiles/tests/fixtures/native-tools)

shellcheck -x "${scripts[@]}"

for script in "${scripts[@]}"; do
  bash -n "$script"
done

git diff --check
export NATIVE_CHECK_BINARY=${NATIVE_CHECK_BINARY:-${FEATURE_OUTPUT:?Registry fixture selects the output directory}/devcorator}
env CGO_ENABLED=0 go build -o "$NATIVE_CHECK_BINARY" ./cmd/devcorator

engine_check() {
  local code=0

  if [[ -f /run/dev-coordination.lock ]]; then
    exec 9< /run/dev-coordination.lock
    flock -w 60 -E 73 9 || return "$?"
  fi

  "$@" 9<&- || code=$?

  if [[ -f /run/dev-coordination.lock ]]; then
    flock -u 9 || return "$?"
    exec 9<&-
  fi

  return "$code"
}

engine_check bash tests/features/verify.sh
engine_check bash tests/agent-features/verify.sh
engine_check bash tests/publication/exercise.sh
engine_check env PROFILE_BINARY="$NATIVE_CHECK_BINARY" PROFILE_PROOF_DIR="$FEATURE_OUTPUT/local-profile" bash tests/profile-runtime/exercise.sh
engine_check bash tests/assembled-agent/exercise.sh
engine_check bash tests/runtime-verify.sh
