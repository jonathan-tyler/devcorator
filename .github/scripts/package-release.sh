#!/usr/bin/env bash
# Host entry point for a release package from a separate trusted-main checkout.
set -euo pipefail

operation=${1:-}
revision=${2:-}
version=${3:-}

if [[ ! $revision =~ ^[0-9a-f]{40}$ ||
      ! ( ( $operation == select && $# == 2 ) || ( $operation == package && $# == 3 ) ) ]]; then
  printf 'Usage: bash %s select FULL_COMMIT_ID | package FULL_COMMIT_ID VERSION\n' "$0" >&2
  exit 2
fi

export GIT_NO_REPLACE_OBJECTS=1
source_root=$(git rev-parse --show-toplevel)
scripts=$(realpath "$(dirname "${BASH_SOURCE[0]}")")
workflow_revision=$(git -C "$scripts" rev-parse HEAD)
cd "$source_root"

if [[ $(git cat-file -t "$revision") != commit ]] ||
   ! git merge-base --is-ancestor "$revision" refs/remotes/origin/main; then
  printf 'Source must be a full commit ID in trusted main history: %s\n' "$revision" >&2
  exit 2
fi

files=$(git status --porcelain=v1 --untracked-files=all)

if [[ -n $files ]]; then
  printf 'Expected a clean source checkout.\n' >&2
  exit 2
fi

if [[ $operation == select ]]; then
  git switch --detach "$revision"
  exit 0
fi

if [[ $(git rev-parse HEAD) != "$revision" ]]; then
  printf 'Source checkout is not at the requested commit: %s\n' "$revision" >&2
  exit 2
fi

printf 'Workflow revision: %s\nSource revision: %s\n' "$workflow_revision" "$revision"

# shellcheck disable=SC1091
source .devcontainer/host/setup.sh
cli_pin=$(< components/overlayprofiles/internal/core/devcontainer-cli-version.txt)
cli_version=$(devcontainer --version)

if [[ $cli_version != "$cli_pin" ]]; then
  printf 'Expected Dev Container CLI %s for the selected source, got %s.\n' "$cli_pin" "$cli_version" >&2
  exit 1
fi

mkdir -p tests/output
output=$(mktemp -d "$source_root/tests/output/release.XXXXXX")
owner=${output##*/}
lab=
owner_label=devcorator.release-packaging
selector="label=$owner_label=$owner"
existing=$(podman ps -aq --no-trunc --filter "$selector")
[[ -z $existing ]]

shutdown() {
  local state

  if [[ -z $lab ]]; then
    lab=$(podman ps -aq --no-trunc --filter "$selector") || return "$?"
  fi

  if [[ -z $lab ]]; then
    return 0
  fi

  [[ $lab =~ ^[a-f0-9]{64}$ ]] || return 1
  [[ $(podman inspect --format '{{index .Config.Labels "devcorator.release-packaging"}}' "$lab") == "$owner" ]] || return 1
  podman stop "$lab" >/dev/null || return "$?"
  state=$(podman inspect --format '{{.State.Status}}' "$lab") || return "$?"
  printf 'Release lab: %s %s (retained)\n' "$lab" "$state" | tee "$output/lab-final.txt" || return "$?"
  [[ $state == exited ]]
}

finish() {
  local code=$?

  trap - EXIT

  if ! shutdown; then
    printf 'Release lab shutdown unverified: owner=%s id=%s\n' "$owner" "$lab" >&2
    code=1
  fi

  exit "$code"
}

trap finish EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

export DEV_PODMAN_EVENTS_SINCE
DEV_PODMAN_EVENTS_SINCE=$(date -u +%FT%TZ)
printf 'Release lab: workspace=%s config=.devcontainer/devcontainer.json initial=absent owner=%s\n' "$source_root" "$owner"

if ! timeout --kill-after=15s 600s devcontainer up \
  --workspace-folder "$source_root" --config "$source_root/.devcontainer/devcontainer.json" \
  --docker-path "$source_root/.devcontainer/host/startup-podman.sh" --docker-compose-path /usr/bin/false \
  --id-label "devcontainer.local_folder=$source_root" --id-label "$owner_label=$owner" \
  > "$output/up.json" 2> "$output/up.log"; then
  printf 'Release lab bootstrap failed; see %s/up.log\n' "$output" >&2
  exit 1
fi

lab=$(jq -er 'select(.outcome == "success") | .containerId' "$output/up.json")
printf 'Release lab ID: %s\n' "$lab"
[[ $lab =~ ^[a-f0-9]{64}$ ]]
podman inspect "$lab" | jq -e --arg owner "$owner" --arg repo "$source_root" --arg socket "$DEV_PODMAN_SOCKET" \
  '.[0] | .State.Running and .Config.Labels["devcorator.release-packaging"] == $owner
    and any(.Mounts[]; .Source == $repo and .Destination == $repo and .RW)
    and any(.Mounts[]; .Source == $socket and .Destination == "/run/podman/podman.sock" and (.RW | not))' \
  > "$output/mount-check.json"

# Stream the workflow's checks into the selected source's existing workspace mount.
entry=(podman exec -i --user nonroot --workdir "$source_root" "$lab")
"${entry[@]}" timeout --kill-after=30s 1200s bash -s -- "$output" "$version" "$revision" \
  < "$scripts/build-release-package.sh" 2>&1 | tee "$output/build.log"
"${entry[@]}" timeout --kill-after=15s 120s bash -s -- "$output" "$version" "$revision" \
  < "$scripts/verify-release-package.sh" 2>&1 | tee "$output/verify.log"
shutdown
trap - EXIT INT TERM

# Promote only complete, verified files, and only after the owned lab has stopped.
mkdir -- "$output/staging"
cp -- "$output/package/devcorator-$version-linux-amd64.tar.gz" \
  "$output/package/devcorator-$version-source.tar.gz" "$output/package/SHA256SUMS" "$output/staging/"
mv -T -- "$output/staging" "$output/artifact"

if [[ -n ${GITHUB_OUTPUT:-} ]]; then
  printf 'artifact_dir=%s\n' "$output/artifact" >> "$GITHUB_OUTPUT"
fi

printf 'Verified release archives: %s/artifact\n' "$output"
