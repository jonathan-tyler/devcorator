#!/usr/bin/env bash
set -euo pipefail

phase=$1

[[ $(<.devcontainer/resource.txt) == 'synthetic adjacent resource' ]]

if [[ "$phase" == initialize ]]; then
  [[ -f /run/.containerenv && "$HOME" == /home/nonroot ]]
  scope=development-lab-cli
else
  [[ -f /run/.containerenv || -f /.dockerenv ]]
  [[ $(id -un) == nonroot && "$HOME" == /home/nonroot ]]
  command -v vi >/dev/null
  command -v opencode >/dev/null
  [[ -f "$HOME/.config/devcorator/agent.conf" ]]
  scope=target-sibling
fi

if [[ "$phase" == post-create-first ]]; then
  [[ "$2" == 'argument with spaces' ]]
fi

printf '%s|%s|%s|%s|%s\n' "$phase" "$scope" "$(id -u)" "$HOME" "$PWD" >> events.log

if [[ "$phase" == post-start && -f fail-required-hook ]]; then
  printf 'Synthetic required hook failure\n' >&2
  exit 37
fi
