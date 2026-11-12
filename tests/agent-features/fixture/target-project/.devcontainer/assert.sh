#!/usr/bin/env bash
# Container-only: real tools in the installed Feature image, without authentication.
set -euo pipefail

trap 'printf "Assertion failed at line %s: %s\n" "$LINENO" "$BASH_COMMAND" >&2' ERR

printf 'Runtime identity: user=%s uid=%s home=%s\n' "$(id -un)" "$(id -u)" "$HOME"
[[ $(id -un) == nonroot && $(id -u) != 0 && "$HOME" == /home/nonroot ]]
[[ $(<"$HOME/preserved-sentinel") == preserve-target-state ]]
printf 'Runtime /tmp mode=%s\n' "$(stat -c '%a' /tmp)"
[[ $(stat -c '%a' /tmp) == 1777 ]]
[[ ! -S /run/podman/podman.sock && ! -e /run/dev-coordination.lock ]]

editor=$(command -v vi)
rpm -qf "$editor"
version=$(vi --version)
printf '%s\n' "${version%%$'\n'*}"

edit=$(mktemp)

trap 'rm -f "$edit"' EXIT
printf 'before\n' > "$edit"
vi -u NONE -i NONE -n -es "$edit" -c '%s/before/after/' -c 'wq'
[[ $(<"$edit") == after ]]
printf 'Vim functional edit: %s before -> after\n' "$editor"

[[ $(opencode --version) == 1.19.5 ]]
help=$(opencode --help 2>&1)
[[ "$help" == *'show help'* && "$help" == *'Commands:'* ]]
/lib64/ld-linux-x86-64.so.2 --list /usr/local/bin/opencode
rpm -q glibc libgcc libstdc++ ca-certificates vim-minimal
printf '625f0f619133f89bbbb2abe37369613dfa1885eba1e50d02170deb62bb42cb6b  /usr/local/share/licenses/opencode/LICENSE\n' | sha256sum --check
printf 'OpenCode non-auth startup: 1.19.5\n'

zsh --version
tesseract --version
magick --version
git --version
delta --version
rpm -q zsh tesseract tesseract-langpack-eng ImageMagick dejavu-sans-fonts git git-delta

proof=$(mktemp -d)

# Keep the synthetic proof in the disposable target until its exact-ID removal.
magick -size 400x100 xc:white -font DejaVu-Sans -pointsize 48 -fill black \
  -gravity center -annotate 0 SYNTHETIC "$proof/ocr.png"
tesseract "$proof/ocr.png" "$proof/ocr" -l eng --psm 7
[[ $(<"$proof/ocr.txt") == SYNTHETIC ]]
git -c init.defaultBranch=main init "$proof/repository"
printf 'before\n' > "$proof/repository/marker"
git -C "$proof/repository" add marker
git -C "$proof/repository" -c user.name=Synthetic -c user.email=synthetic@example.invalid commit -m 'Add marker'
printf 'after\n' > "$proof/repository/marker"
git -C "$proof/repository" diff --color=always > "$proof/diff"
delta --paging=never < "$proof/diff"
zsh -f -c 'source "$HOME/.config/devcorator/agent.conf"; [[ "$environment" == synthetic && "$editor" == vi ]]'
printf 'Intended-user shell, Git commit/diff, Delta and OCR: passed\n'

[[ $(<"$HOME/.vimrc") == 'set nocompatible
set backspace=indent,eol,start' ]]

[[ $(<"$HOME/.config/devcorator/agent.conf") == 'environment=synthetic
editor=vi' ]]

for relative in .vimrc .config/devcorator/agent.conf; do
  target=$HOME/$relative

  [[ $(stat -c '%u:%g %a' "$target") == "$(id -u):$(id -g) 644" ]]
  source_hash=$(sha256sum ".devcontainer/dotfiles-agent/target.files/$relative")
  target_hash=$(sha256sum "$target")
  [[ ${source_hash%% *} == "${target_hash%% *}" ]]
  printf '%s\n' "$target_hash"
  printf 'Synthetic overwrite/destination: %s owner/mode=%s\n' "$relative" "$(stat -c '%u:%g %a' "$target")"
done

for relative in .config .config/devcorator; do
  [[ $(stat -c '%u:%g %a' "$HOME/$relative") == "$(id -u):$(id -g) 755" ]]
done
