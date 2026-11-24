#!/usr/bin/env bash
# Host-only: source before the CLI; --check is the named configurations' preflight.

devcorator_select_config() {
  local selected

  if [[ $# -gt 1 ]]; then
    printf 'Usage: source .devcontainer/setup-profile-host.sh [absolute-directory]\n' >&2
    return 1
  fi

  if [[ ${1:-} == --check ]]; then
    selected=${DEV_CONFIG_SOURCE:-}
  else
    selected=${1:-${DEV_CONFIG_SOURCE:-${XDG_CONFIG_HOME:-${HOME:?HOME is required}/.config}/devcorator}}
  fi

  if [[ "$selected" != /* || "$selected" == *','* || "$selected" == *$'\n'* ]]; then
    printf 'Select an absolute Devcorator directory without commas or newlines; source .devcontainer/setup-profile-host.sh first.\n' >&2
    return 1
  fi

  if [[ ! -d "$selected" || ! -r "$selected" || ! -x "$selected" ]]; then
    printf 'Devcorator source unavailable: %s. Select an existing readable directory; no host directory was created.\n' "$selected" >&2
    return 1
  fi

  selected=$(realpath -e -- "$selected") || return "$?"

  if [[ "$selected" == *','* || "$selected" == *$'\n'* ]]; then
    printf 'The resolved Devcorator directory must not contain commas or newlines.\n' >&2
    return 1
  fi

  export DEV_CONFIG_SOURCE="$selected"
}

devcorator_select_config "$@"
