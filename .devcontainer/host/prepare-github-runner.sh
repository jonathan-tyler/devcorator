#!/usr/bin/env bash
# Bootstrap a GitHub-hosted Linux runner, not the application toolchain.
set -euo pipefail

sudo apt-get update
sudo apt-get install --yes podman uidmap jq
systemctl --user start podman.socket

pin=$(< components/overlayprofiles/internal/core/devcontainer-cli-version.txt)
prefix=${RUNNER_TEMP:?}/devcontainer-cli
npm install --prefix "$prefix" --ignore-scripts --no-audit --no-fund "@devcontainers/cli@$pin"
printf '%s\n' "$prefix/node_modules/.bin" >> "${GITHUB_PATH:?}"
