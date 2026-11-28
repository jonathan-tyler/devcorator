#!/usr/bin/env bash
# Container-only: exercise real installer rejection before any package/home mutation.
set -euo pipefail

[[ $(id -u) == 0 ]]
tools=$PWD/.devcontainer/features/tools/install.sh
dotfiles=$PWD/.devcontainer/features/dotfiles/install.sh
scratch=$(mktemp -d)

trap 'rm -f "$scratch/install.sh" "$scratch/release.env" "$scratch/sentinel" "$scratch/bin/"*; rmdir "$scratch/bin" "$scratch"' EXIT
mkdir "$scratch/bin"

# Copying has no editor/runtime dependency, even though metadata orders the combined profile.
for tool in bash getent id dirname install; do
  ln -s "$(command -v "$tool")" "$scratch/bin/$tool"
done

env PATH="$scratch/bin" _REMOTE_USER=nonroot _REMOTE_USER_HOME=/home/nonroot bash "$dotfiles"
printf 'Dotfiles copying succeeded with neither vi nor opencode on installer PATH\n'

rejects() {
  local expected=$1
  shift
  local output

  if output=$("$@" 2>&1); then
    printf 'Invalid installer input was accepted: %s\n' "$*" >&2
    exit 1
  fi

  [[ "$output" == *"$expected"* ]]
  printf 'Rejected invalid input: %s\n' "$expected"
}

rejects 'remote user is required' env -u _REMOTE_USER -u _REMOTE_USER_HOME bash "$dotfiles"
rejects 'remote home is required' env -u _REMOTE_USER_HOME _REMOTE_USER=nonroot bash "$dotfiles"
rejects 'Unknown remote user' env _REMOTE_USER=missing-synthetic-user _REMOTE_USER_HOME=/home/nonroot bash "$dotfiles"
rejects 'existing absolute home' env _REMOTE_USER=nonroot _REMOTE_USER_HOME=relative bash "$dotfiles"
rejects 'existing absolute home' env _REMOTE_USER=nonroot _REMOTE_USER_HOME=/root bash "$dotfiles"
rejects 'existing absolute home' env _REMOTE_USER=root _REMOTE_USER_HOME=/root bash "$dotfiles"

printf 'untouched\n' > "$scratch/sentinel"
mv /home/nonroot/.vimrc /home/nonroot/.vimrc.saved
ln -s "$scratch/sentinel" /home/nonroot/.vimrc
rejects 'Refusing symlink destination' env _REMOTE_USER=nonroot _REMOTE_USER_HOME=/home/nonroot bash "$dotfiles"
[[ $(<"$scratch/sentinel") == untouched ]]
rm /home/nonroot/.vimrc
mv /home/nonroot/.vimrc.saved /home/nonroot/.vimrc

cp "$tools" "$scratch/install.sh"
rejects 'release.env: No such file' bash "$scratch/install.sh"

cp .devcontainer/invalid-release.env "$scratch/release.env"
rejects 'exact stable major-1 release' bash "$scratch/install.sh"

cp "$dotfiles" "$scratch/install.sh"
rejects 'payload is missing' env _REMOTE_USER=nonroot _REMOTE_USER_HOME=/home/nonroot bash "$scratch/install.sh"
