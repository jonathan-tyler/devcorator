#!/usr/bin/env bash
set -euo pipefail

repo=$(realpath "$(dirname "${BASH_SOURCE[0]}")/..")
cd "$repo"
shellcheck development/*.sh .devcontainer/*.sh tests/*.sh tests/fixtures/sibling/*.sh

for script in development/*.sh .devcontainer/*.sh tests/*.sh tests/fixtures/sibling/*.sh; do
  bash -n "$script"
done

jq -e . .devcontainer/devcontainer.json tests/fixtures/sibling/devcontainer.json >/dev/null
git diff --check
bash tests/smoke.sh
