#!/usr/bin/env bash
# Physical-host-only smoke: initialization runs here, not in the development lab.
set -euo pipefail

repo=$(realpath "$(dirname "${BASH_SOURCE[0]}")/../../..")
cd "$repo"
[[ ! -f /run/.containerenv && ! -f /.dockerenv ]]
binary=${PROFILE_BINARY:?Build the native process in the development lab first}
run=${PROFILE_PROOF_DIR:?Select an exclusively owned output directory}
mkdir "$run"
project=$run/target-project
profile=$run/overlay-profiles/agent
owner=$(basename "$(dirname "$run")")-physical-host
owner=${owner,,}
export PROFILE_IMAGE=localhost/$owner-project:latest
export PROFILE_SUBJECT_NAME=$owner-subject
export TMPDIR=$run/tmp
export XDG_CONFIG_HOME=$run/settings
export REGISTRY_AUTH_FILE=$run/registry-auth.json
export DOCKER_CONFIG=$run/docker
mkdir -p "$project/.devcontainer" "$profile" "$TMPDIR" "$DOCKER_CONFIG" "$XDG_CONFIG_HOME"
printf '{}\n' > "$REGISTRY_AUTH_FILE"
cp tests/profile-runtime/fixture/target-project/.devcontainer/* "$project/.devcontainer/"
cp -R tests/profile-runtime/fixture/overlay-profiles/agent/. "$profile/"

finish() {
  local code=$? id directory
  trap - EXIT

  for id in $(podman ps -aq --filter "label=devcorator.profile=$profile"); do
    podman rm -f "$id" >/dev/null || code=1
    ! podman container exists "$id" || code=1
    printf 'Physical-host disposable subject %s removed\n' "$id"
  done

  if podman image exists "$PROFILE_IMAGE"; then
    podman image untag "$PROFILE_IMAGE" || code=1
  fi

  for directory in "$project" "$run/overlay-profiles" "$TMPDIR"; do
    find "$directory" -type f -delete || code=1
    find "$directory" -depth -type d -exec rmdir -- '{}' \; || code=1
  done

  printf 'Physical-host output=%s cleanup-exit=%s; shared images/cache retained\n' "$run" "$code"
  exit "$code"
}

trap finish EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

podman build --jobs=1 --memory=512m --tag "$PROFILE_IMAGE" tests/profile-runtime/fixture > "$run/build.log" 2>&1
sha256sum "$project/.devcontainer/"* "$profile/devcontainer.json" "$profile/proof/"* > "$run/sources.before"
printf 'Physical-host CLI context: uid=%s HOME=%s workspace=%s initial=absent owner=%s\n' "$(id -u)" "$HOME" "$project" "$owner"

if CONTAINER_HOST="unix://$run/absent.sock" "$binary" up --workspace-folder "$project" --profile "$profile" > "$run/missing-engine.json" 2> "$run/missing-engine.log"; then
  printf 'Unavailable engine incorrectly accepted\n' >&2
  exit 1
fi

grep -F 'accessible rootless linux/amd64 Podman engine' "$run/missing-engine.log"
"$binary" up --workspace-folder "$project" --profile "$profile" > "$run/fresh.json" 2> "$run/fresh.log"
subject=$(jq -er .containerId "$run/fresh.json")
printf 'Physical-host disposable subject ID=%s\n' "$subject"
grep -F "initialize|physical-host-cli|$(id -u)|$HOME|$project" "$project/events.log"

podman stop "$subject" >/dev/null
"$binary" up --workspace-folder "$project" --profile "$profile" > "$run/restart.json" 2> "$run/restart.log"
[[ $(jq -er .containerId "$run/restart.json") == "$subject" && $(jq -r .reused "$run/restart.json") == true ]]

sha256sum "$project/.devcontainer/"* "$profile/devcontainer.json" "$profile/proof/"* > "$run/sources.after"
cmp "$run/sources.before" "$run/sources.after"
printf 'Physical-host initialize, native fresh/reuse and unavailable-engine/source-preservation checks passed\n'
