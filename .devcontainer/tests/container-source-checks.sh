#!/usr/bin/env bash
set -euo pipefail

test -f /run/.containerenv
test "$(id -u)" -ne 0
test -z "$(gofmt -l .devcontainer/tests/*.go .devcontainer/tests/fixtures/go/main.go)"
go vet ./.devcontainer/tests
