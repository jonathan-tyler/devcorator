#!/usr/bin/env bash
# Container-only: invoke through the selected development container.
set -euo pipefail

[[ -f /run/.containerenv && $(id -u) != 0 && "$HOME" == /home/nonroot ]]
go version
gopls version
devcontainer --version
# Generated and preserved output is not maintained Go source.
unformatted=$(git ls-files -z -- '*.go' | xargs -0 -r gofmt -l)
[[ -z "$unformatted" ]]
node --check tests/registry/manifest.mjs
go vet ./... ./.devcontainer/cli-notice
go test -count=1 -v ./... ./.devcontainer/cli-notice
