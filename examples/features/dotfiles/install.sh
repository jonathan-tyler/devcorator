#!/usr/bin/env bash
set -euo pipefail

: "${_REMOTE_USER:?Dev Container remote user is required}"
: "${_REMOTE_USER_HOME:?Dev Container remote home is required}"

if [[ $(id -u) != 0 || ! -d "$_REMOTE_USER_HOME" || "$_REMOTE_USER_HOME" != /* ]]; then
  printf 'Expected root during build and an existing absolute remote home.\n' >&2
  exit 1
fi

source_dir=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)/target.files
cp -R -- "$source_dir/." "$_REMOTE_USER_HOME/"

shopt -s globstar dotglob nullglob

for path in "$source_dir"/**; do
  relative=${path#"$source_dir/"}
  chown -- "$_REMOTE_USER:$(id -gn "$_REMOTE_USER")" "$_REMOTE_USER_HOME/$relative"
done

printf 'Dotfiles copied to %s for %s\n' "$_REMOTE_USER_HOME" "$_REMOTE_USER"
