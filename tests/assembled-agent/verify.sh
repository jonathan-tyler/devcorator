#!/usr/bin/env bash
# Host-only: caller serializes engine work; the registry fixture owns scoped trust.
set -euo pipefail

repo=$(realpath "$(dirname "${BASH_SOURCE[0]}")/../..")
cd "$repo"
shellcheck -x tests/assembled-agent/*.sh examples/profiles/agent/.devcontainer/*/install.sh

for script in tests/assembled-agent/*.sh; do
  bash -n "$script"
done

git diff --check
exec bash tests/publication/with-registry.sh bash tests/assembled-agent/exercise.sh
