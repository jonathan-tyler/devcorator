#!/usr/bin/env bash
set -euo pipefail

: "${_REMOTE_USER:?Dev Container remote user is required}"
: "${_REMOTE_USER_HOME:?Dev Container remote home is required}"

if ! account=$(getent passwd "$_REMOTE_USER"); then
  printf 'Unknown remote user: %s\n' "$_REMOTE_USER" >&2
  exit 1
fi

IFS=: read -r _ _ user_id group_id _ account_home _ <<< "$account"

if [[ $(id -u) != 0 || "$user_id" == 0 || "$_REMOTE_USER_HOME" != /* ||
  "$_REMOTE_USER_HOME" != "$account_home" || ! -d "$_REMOTE_USER_HOME" || -L "$_REMOTE_USER_HOME" ]]; then
  printf 'Expected root during build and the existing absolute home of a nonroot remote user.\n' >&2
  exit 1
fi

# Refuse destination links rather than writing through them outside the synthetic home.
for relative in .vimrc .config .config/devcorator .config/devcorator/agent.conf; do
  if [[ -L "$_REMOTE_USER_HOME/$relative" ]]; then
    printf 'Refusing symlink destination: %s\n' "$relative" >&2
    exit 1
  fi
done

command -v vi >/dev/null
command -v opencode >/dev/null
source_dir=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)/target.files

if [[ ! -f "$source_dir/.vimrc" || ! -f "$source_dir/.config/devcorator/agent.conf" ]]; then
  printf 'Synthetic dotfile payload is missing.\n' >&2
  exit 1
fi

install -d -m 0755 -o "$user_id" -g "$group_id" \
  "$_REMOTE_USER_HOME/.config" "$_REMOTE_USER_HOME/.config/devcorator"
install -m 0644 -o "$user_id" -g "$group_id" "$source_dir/.vimrc" "$_REMOTE_USER_HOME/.vimrc"
install -m 0644 -o "$user_id" -g "$group_id" \
  "$source_dir/.config/devcorator/agent.conf" "$_REMOTE_USER_HOME/.config/devcorator/agent.conf"
printf 'Agent dotfiles installed: home=%s owner=%s:%s\n' "$_REMOTE_USER_HOME" "$user_id" "$group_id"
