#!/usr/bin/env bash
set -euo pipefail

phase=$1

[[ $(<.devcontainer/resource.txt) == 'synthetic adjacent resource' ]]

if [[ "$phase" == initialize ]]; then
  [[ -f /run/.containerenv && $(id -un) == nonroot && "$HOME" == /home/nonroot ]]
  scope=development-lab-cli
else
  [[ -f /run/.containerenv || -f /.dockerenv ]]
  [[ $(id -un) == nonroot && "$HOME" == /home/nonroot ]]
  [[ $(</usr/local/share/profile-proof.txt) == 'selected-option:synthetic profile resource' ]]

  if [[ -f .devcontainer/expect-published-greeting ]]; then
    [[ -f /usr/local/share/devcorator-publication/message.txt ]]
    [[ $(</usr/local/share/devcorator-publication/message.txt) == $(<.devcontainer/expect-published-greeting) ]]
  else
    hello | grep -F 'profile-oci-proof, nonroot!' >/dev/null
  fi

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
