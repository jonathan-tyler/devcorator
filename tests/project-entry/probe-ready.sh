#!/usr/bin/env bash
# Exact-ID observation only: no installation, worker launch or authority widening.
set -euo pipefail

[[ $(pwd -P) == "$1" && $(git rev-parse HEAD) == "$2" ]]
[[ $(id -u) == "$3" && $(id -g) == "$4" && "$HOME" == /home/nonroot ]]
pwd -P
git rev-parse HEAD
id
go version
gopls version
devcontainer --version
[[ $(project-tool) == synthetic-tool ]]
[[ $(< /home/nonroot/.config/project-entry/revision) == "$5" ]]
printf 'Installed synthetic dotfiles: %s\n' "$5"
dev-environment-check
