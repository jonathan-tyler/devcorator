#!/usr/bin/env bash
set -euo pipefail

[[ $(id -un) == nonroot && $HOME == /home/nonroot ]]
command -v vi
opencode --version
[[ -f $HOME/.vimrc && -f $HOME/.config/devcorator/agent.conf ]]
[[ ! -e $HOME/.local/share/opencode/auth.json ]]
[[ -w /tmp ]]
printf 'Synthetic target entry, tools, dotfiles and writable tmp passed\n'
