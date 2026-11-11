#!/usr/bin/env bash
# Development-lab-only native local-profile lifecycle and source preservation.
set -euo pipefail

repo=$(realpath "$(dirname "${BASH_SOURCE[0]}")/../..")
cd "$repo"
[[ -f /run/.containerenv && $(id -un) == nonroot && "$HOME" == /home/nonroot ]]
run=${PROFILE_PROOF_DIR:?Select an exclusively owned output directory}
mkdir "$run"
binary=${PROFILE_BINARY:-$run/devcorator}

if [[ -z ${PROFILE_BINARY:-} ]]; then
  env CGO_ENABLED=0 go build -o "$binary" ./cmd/devcorator
fi

{
  git rev-parse HEAD
  git status --porcelain=v1 --untracked-files=all
  go version -m "$binary"
  sha256sum "$binary"
} > "$run/native-provenance.txt"

project=$run/target-project
profile=$run/overlay-profiles/agent
owner=$(basename "$(dirname "$run")")-$(basename "$run")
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
    printf 'Local-profile disposable subject %s removed\n' "$id"
  done

  if podman image exists "$PROFILE_IMAGE"; then
    podman image untag "$PROFILE_IMAGE" || code=1
  fi

  for directory in "$project" "$run/overlay-profiles" "$TMPDIR"; do
    find "$directory" -type f -delete || code=1
    find "$directory" -depth -type d -exec rmdir -- '{}' \; || code=1
  done

  printf 'Local-profile output=%s cleanup-exit=%s; worker unchanged, shared images/cache retained\n' "$run" "$code"
  exit "$code"
}

trap finish EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

podman build --jobs=1 --memory=512m --tag "$PROFILE_IMAGE" tests/profile-runtime/fixture > "$run/build.log" 2>&1
sha256sum "$project/.devcontainer/"* "$profile/devcontainer.json" "$profile/proof/"* > "$run/sources.before"
printf 'Development-lab CLI context: uid=%s HOME=%s workspace=%s initial=absent owner=%s engine=%s\n' "$(id -u)" "$HOME" "$project" "$owner" "$CONTAINER_HOST"

if CONTAINER_HOST="unix://$run/absent.sock" "$binary" up --workspace-folder "$project" --profile "$profile" > "$run/missing-engine.json" 2> "$run/missing-engine.log"; then
  printf 'Unavailable engine incorrectly accepted\n' >&2
  exit 1
fi

grep -F 'accessible rootless linux/amd64 Podman engine' "$run/missing-engine.log"
"$binary" up --workspace-folder "$project" --profile "$profile" > "$run/fresh.json" 2> "$run/fresh.log"
subject=$(jq -er .containerId "$run/fresh.json")
printf 'Local-profile disposable subject ID=%s\n' "$subject"
grep -F "initialize|development-lab-cli|$(id -u)|$HOME|$project" "$project/events.log"
podman inspect "$subject" > "$run/fresh-inspect.json"
jq -e --arg workspace "$project" '.[0] | .Config.User == "nonroot" and any(.Mounts[]; .Source == $workspace and .Destination == $workspace)' "$run/fresh-inspect.json" >/dev/null
podman exec "$subject" bash -c '[[ $(</usr/local/share/profile-proof.txt) == "selected-option:synthetic profile resource" ]] && hello' > "$run/installed-payload.log"
grep -F 'profile-oci-proof, nonroot!' "$run/installed-payload.log"

podman stop "$subject" >/dev/null
"$binary" up --workspace-folder "$project" --profile "$profile" > "$run/restart.json" 2> "$run/restart.log"
[[ $(jq -er .containerId "$run/restart.json") == "$subject" && $(jq -r .reused "$run/restart.json") == true ]]

sha256sum "$project/.devcontainer/"* "$profile/devcontainer.json" "$profile/proof/"* > "$run/sources.after"
cmp "$run/sources.before" "$run/sources.after"
printf 'Lab-native local profile, initialize, installed payload, fresh/reuse and unavailable-engine/source-preservation checks passed\n'
