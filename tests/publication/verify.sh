#!/usr/bin/env bash
# Host-only entrypoint; the caller serializes engine work when sharing a host.
set -euo pipefail

repo=$(realpath "$(dirname "${BASH_SOURCE[0]}")/../..")
cd "$repo"
shellcheck .devcontainer/setup-host.sh tests/publication/*.sh tests/publication/feature/install.sh

for script in tests/publication/*.sh tests/publication/feature/install.sh; do
  bash -n "$script"
done

jq -e . tests/publication/feature/devcontainer-feature.json >/dev/null
jq -e . tests/publication/fixture/devcontainer.json >/dev/null
git diff --check
bash tests/publication/with-registry.sh bash tests/publication/exercise.sh
