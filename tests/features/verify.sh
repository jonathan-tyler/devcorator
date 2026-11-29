#!/usr/bin/env bash
# Development-lab-only: real CLI build/start/exec and target-sibling assertions.
set -euo pipefail

repo=$(realpath "$(dirname "${BASH_SOURCE[0]}")/../..")
cd "$repo"
[[ -f /run/.containerenv && "$HOME" == /home/nonroot ]]
export DEV_UID DEV_GID
DEV_UID=$(id -u)
DEV_GID=$(id -g)

mkdir -p tests/output
run=$(mktemp -d "$repo/tests/output/${TEST_RUN_PREFIX:-devcorator}-features.XXXXXX")
workspace=$run/target-project
mkdir "$workspace"
FEATURE_TEST_OWNER=$(basename "$run")
export FEATURE_TEST_OWNER
base=registry.access.redhat.com/hi/core-runtime@sha256:c6126191efaf01758b5d4ef1ce35e4f5cce5fa994ca0e9168c8699d4e46d7a5f
subject=
sentinel=
install -m 0700 components/overlayprofiles/internal/infrastructure/podman-provider.sh "$run/podman-provider"
provider=(--workspace-folder "$workspace" --docker-path "$run/podman-provider" --docker-compose-path /usr/bin/false)
labels=(--id-label "devcontainer.local_folder=$workspace" --id-label "devcorator.feature-test=$FEATURE_TEST_OWNER")

finish() {
  local exit_code=$?
  trap - EXIT
  local id

  for id in $(podman ps -aq --filter "label=devcorator.feature-test=$FEATURE_TEST_OWNER"); do
    podman stop "$id" >/dev/null || exit_code=1
    [[ $(podman inspect --format '{{.State.Status}}' "$id") == exited ]] || exit_code=1
    printf 'Feature subject: %s stopped; removing disposable container\n' "$id"
    podman rm "$id" >/dev/null || exit_code=1
  done

  for id in $(podman images -q --no-trunc --filter "label=devcorator.feature-fixture=$FEATURE_TEST_OWNER" --filter dangling=false); do
    podman image rm --no-prune "$id" >/dev/null || exit_code=1
  done

  if [[ -n "$sentinel" ]]; then
    [[ $(podman inspect --format '{{.State.Status}}' "$sentinel") == created ]] || exit_code=1
    podman image exists "$base" || exit_code=1
    printf 'Sentinel %s and shared base preserved; removing owned sentinel only\n' "$sentinel"
    podman rm "$sentinel" >/dev/null || exit_code=1
  fi

  # Only these original, known files were copied into this uniquely owned directory.
  rm -f "$workspace/.devcontainer/Containerfile" "$workspace/.devcontainer/devcontainer.json" \
    "$workspace/.devcontainer/devcontainer-lock.json" \
    "$workspace/.devcontainer/assert.sh" \
    "$workspace/.devcontainer/tools/install.sh" "$workspace/.devcontainer/tools/devcontainer-feature.json" \
    "$workspace/.devcontainer/dotfiles/install.sh" "$workspace/.devcontainer/dotfiles/devcontainer-feature.json" \
    "$workspace/.devcontainer/dotfiles/target.files/.vimrc" \
    "$workspace/.devcontainer/dotfiles/target.files/.config/devcorator/example.conf"
  rmdir "$workspace/.devcontainer/dotfiles/target.files/.config/devcorator" \
    "$workspace/.devcontainer/dotfiles/target.files/.config" \
    "$workspace/.devcontainer/dotfiles/target.files" "$workspace/.devcontainer/dotfiles" \
    "$workspace/.devcontainer/tools" "$workspace/.devcontainer" "$workspace" || exit_code=1
  printf 'Feature output: %s; cleanup exit=%s\n' "$run" "$exit_code"
  exit "$exit_code"
}

trap finish EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

mkdir "$workspace/.devcontainer"
cp tests/features/fixture/target-project/.devcontainer/* "$workspace/.devcontainer/"
jq --arg name "$FEATURE_TEST_OWNER-subject" '.runArgs += ["--name="+$name]' tests/features/fixture/target-project/.devcontainer/devcontainer.json > "$workspace/.devcontainer/devcontainer.json"
cp -R examples/features/tools examples/features/dotfiles "$workspace/.devcontainer/"

printf 'Feature subject: workspace=%s config=.devcontainer/devcontainer.json initial=absent owner=%s\n' "$workspace" "$FEATURE_TEST_OWNER"
podman run --rm --name "$FEATURE_TEST_OWNER-base-probe" --user 0 --cpus=2 --memory=1g --entrypoint /bin/bash \
  --mount "type=bind,source=$repo/tests/features/base-assert.sh,target=/base-assert.sh,readonly" \
  "$base" /base-assert.sh | tee "$run/base.log"
sentinel=$(podman create --name "$FEATURE_TEST_OWNER-sentinel" --label "devcorator.feature-sentinel=$FEATURE_TEST_OWNER" "$base")
devcontainer build "${provider[@]}" --buildkit=never --no-cache > "$run/build.json" 2> "$run/build.log"

# Native ordering must override the deliberately reversed declaration in the fixture.
tools_line=$(grep -n -m1 'Tools installed:' "$run/build.log" | cut -d: -f1)
dotfiles_line=$(grep -n -m1 'Dotfiles copied to' "$run/build.log" | cut -d: -f1)
[[ "$tools_line" -lt "$dotfiles_line" ]]
printf 'Native Feature order: tools line=%s before dotfiles line=%s\n' "$tools_line" "$dotfiles_line"

devcontainer up "${provider[@]}" --buildkit=never "${labels[@]}" > "$run/up.json" 2> "$run/up.log"
subject=$(jq -er .containerId "$run/up.json")
printf 'Feature subject ID: %s\n' "$subject"
podman inspect "$subject" | jq '.[0] | {Id,Image,User:.Config.User,Mounts}' > "$run/identity.json"
jq -e --arg workspace "$workspace" \
  '(.Mounts | length) == 1 and .Mounts[0].Source == $workspace and .Mounts[0].Destination == $workspace' \
  "$run/identity.json" >/dev/null
devcontainer exec "${provider[@]}" "${labels[@]}" bash .devcontainer/assert.sh | tee "$run/assert.log"

diff -r examples/features/tools "$workspace/.devcontainer/tools"
diff -r examples/features/dotfiles "$workspace/.devcontainer/dotfiles"
printf 'Original Feature inputs unchanged.\n'
