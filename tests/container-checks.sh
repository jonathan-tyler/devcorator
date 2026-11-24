#!/usr/bin/env bash
# Container-only: invoke through the selected development container.
set -euo pipefail

[[ -f /run/.containerenv && $(id -u) != 0 && "$HOME" == /home/nonroot ]]
go version
gopls version
devcontainer --version
[[ -z $(gofmt -l cmd components architecture registry internal tests .devcontainer/cli-notice) ]]
node --check tests/registry/manifest.mjs
go vet ./... ./.devcontainer/cli-notice
go test -count=1 -v ./... ./.devcontainer/cli-notice
