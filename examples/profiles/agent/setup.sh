#!/usr/bin/env bash
# Seed synthetic resources only into an explicitly selected configuration root.
set -euo pipefail

if [[ $# != 1 || "$1" != /* || ! -d "$1" || -L "$1" ]]; then
  printf 'Usage: bash examples/profiles/agent/setup.sh /absolute/existing/config-directory\n' >&2
  exit 1
fi

selected=$(realpath -e -- "$1")
source_dir=$(realpath -e -- "$(dirname -- "${BASH_SOURCE[0]}")")
profile="$selected/overlay-profiles/agent"

# Validate every destination before copying anything. Existing settings are never merged or replaced.
for relative in config.jsonc overlay-profiles overlay-profiles/agent; do
  destination="$selected/$relative"

  if [[ -L "$destination" || ( -e "$destination" && "$relative" != config.jsonc && ! -d "$destination" ) ||
    ( -e "$destination" && "$relative" == config.jsonc && ! -f "$destination" ) ]]; then
    printf 'Configuration conflict: %s\n' "$destination" >&2
    exit 1
  fi
done

resources_file=$(mktemp)

trap 'rm -f -- "$resources_file"' EXIT
find "$source_dir/devcontainer.json" "$source_dir/features" -type f -print0 > "$resources_file"
mapfile -d '' resources < "$resources_file"

for source in "${resources[@]}"; do
  relative=${source#"$source_dir/"}
  destination="$profile/$relative"
  parent=$(dirname -- "$destination")

  while [[ "$parent" != "$selected" ]]; do
    if [[ -L "$parent" || ( -e "$parent" && ! -d "$parent" ) ]]; then
      printf 'Profile conflict: %s\n' "$parent" >&2
      exit 1
    fi

    parent=$(dirname -- "$parent")
  done

  if [[ -L "$destination" || ( -e "$destination" && ! -f "$destination" ) ]]; then
    printf 'Profile conflict: %s\n' "$destination" >&2
    exit 1
  fi

  if [[ -f "$destination" ]] && ! cmp -s -- "$source" "$destination"; then
    printf 'Profile conflict: %s; existing bytes preserved.\n' "$destination" >&2
    exit 1
  fi
done

for source in "${resources[@]}"; do
  relative=${source#"$source_dir/"}
  destination="$profile/$relative"
  mkdir -p -- "$(dirname -- "$destination")"
  cp --no-clobber -- "$source" "$destination"
  cmp -- "$source" "$destination"
done

if [[ ! -e "$selected/config.jsonc" ]]; then
  (set -o noclobber; printf '{}\n' > "$selected/config.jsonc")
fi

printf 'Synthetic agent profile ready: %s\nSelect explicitly with --overlay; no environment was modified.\n' "$profile"
