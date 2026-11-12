#!/usr/bin/env bash
# Container-only: invoke through the selected development container.
set -euo pipefail

[[ -f /run/.containerenv && $(id -u) != 0 && "$HOME" == /home/nonroot ]]
go version
gopls version
devcontainer --version
[[ -z $(gofmt -l cmd components architecture tests/assembled-agent tests/agent-profile) ]]
go vet ./...
go test -count=1 -v ./...
