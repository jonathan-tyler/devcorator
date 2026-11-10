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
env CGO_ENABLED=0 go build -o "${NATIVE_CHECK_BINARY:?Host selects the native smoke artifact}" ./cmd/devcorator

bash tests/features/verify.sh
bash tests/agent-features/verify.sh
bash tests/publication/exercise.sh
bash tests/assembled-agent/exercise.sh
bash tests/runtime-verify.sh
