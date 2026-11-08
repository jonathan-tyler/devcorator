#!/usr/bin/env bash
# Container-only: exercise real installer rejection before any package/home mutation.
set -euo pipefail

[[ $(id -u) == 0 ]]
tools=$PWD/.devcontainer/agent-tools/install.sh
dotfiles=$PWD/.devcontainer/agent-dotfiles/install.sh
scratch=$(mktemp -d)
trap 'rm -f "$scratch/install.sh" "$scratch/release.env"; rmdir "$scratch"' EXIT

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

cp "$tools" "$scratch/install.sh"
rejects 'release.env: No such file' bash "$scratch/install.sh"
cp .devcontainer/invalid-release.env "$scratch/release.env"
rejects 'exact stable major-1 release' bash "$scratch/install.sh"
cp "$dotfiles" "$scratch/install.sh"
rejects 'payload is missing' env _REMOTE_USER=nonroot _REMOTE_USER_HOME=/home/nonroot bash "$scratch/install.sh"
