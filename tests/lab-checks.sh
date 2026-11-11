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

bash tests/features/verify.sh
bash tests/agent-features/verify.sh
bash tests/publication/exercise.sh
PROFILE_BINARY="$NATIVE_CHECK_BINARY" PROFILE_PROOF_DIR="$FEATURE_OUTPUT/local-profile" bash tests/profile-runtime/exercise.sh
bash tests/assembled-agent/exercise.sh
bash tests/runtime-verify.sh
