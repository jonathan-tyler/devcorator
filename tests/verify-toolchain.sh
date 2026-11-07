#!/usr/bin/env bash
set -euo pipefail

test "$(id -u)" -ne 0
test "$HOME" = /home/nonroot
test -w "$HOME"
go version
gopls version
node --version
npm --version
devcontainer --version
git --version
dev-podman version

fixture=${1:?Expected a disposable Go fixture directory}
test -z "$(gofmt -l "$fixture/main.go")"
go build -o "$fixture/hello" "$fixture/main.go"
observed=$("$fixture/hello")
test "$observed" = go-toolchain-ok
printf 'GO: %s\n' "$observed"
