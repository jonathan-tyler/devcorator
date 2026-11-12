#!/usr/bin/env bash
# Container-only: observe installed published bytes, not a host tool bind mount.
set -euo pipefail

version=$1
revision=$2

[[ $(id -un) == nonroot && $(id -u) == 1000 && "$HOME" == /home/nonroot ]]
[[ $(stat -c '%a' /tmp) == 1777 ]]
[[ $(opencode --version) == "$version" ]]
opencode --help >/dev/null 2>&1
rpm -qf "$(command -v vi)"

edit=$(mktemp)

trap 'rm -f "$edit"' EXIT
printf 'before\n' > "$edit"
vi -u NONE -i NONE -n -es "$edit" -c '%s/before/after/' -c 'wq'
[[ $(<"$edit") == after ]]

[[ $(<"$HOME/.vimrc") == 'set nocompatible
set backspace=indent,eol,start' ]]
[[ $(<"$HOME/.config/devcorator/agent.conf") == "environment=synthetic
editor=vi
revision=$revision" ]]

for relative in .vimrc .config/devcorator/agent.conf; do
  [[ $(stat -c '%u:%g %a' "$HOME/$relative") == '1000:1000 644' ]]
  sha256sum "$HOME/$relative"
done

printf 'Installed agent: OpenCode=%s Vim functional; dotfiles revision=%s owned by nonroot\n' "$version" "$revision"
