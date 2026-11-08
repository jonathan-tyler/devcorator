#!/usr/bin/env bash
# Container-only: executed through the Dev Container CLI in the disposable fixture.
set -euo pipefail

[[ $(id -un) == nonroot && $(id -u) != 0 && "$HOME" == /home/nonroot ]]
[[ $(printf '{"values":[2,3,5]}' | jq -er '.values | add') == 10 ]]
printf 'Installed jq: %s; JSON sum=10\n' "$(jq --version)"

source_dir=$PWD/.devcontainer/dotfiles/target.files
shopt -s globstar dotglob nullglob

for source in "$source_dir"/**; do
  relative=${source#"$source_dir/"}
  target=$HOME/$relative
  [[ $(stat -c '%u:%g' "$target") == "$(id -u):$(id -g)" ]]

  if [[ -f "$source" ]]; then
    source_hash=$(sha256sum "$source")
    target_hash=$(sha256sum "$target")
    [[ ${source_hash%% *} == "${target_hash%% *}" ]]
    printf 'Matching dotfile: %s owner=%s\n' "$relative" "$(stat -c '%u:%g' "$target")"
  fi
done

[[ -f "$HOME/.vimrc" && -f "$HOME/.config/devcorator/example.conf" ]]
