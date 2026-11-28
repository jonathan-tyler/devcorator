#!/usr/bin/env bash
# Host-only orchestration; the canonical development container owns all toolchain work.
set -euo pipefail

repo=$(realpath "$(dirname "${BASH_SOURCE[0]}")/../../..")
cd "$repo"
: "${DEV_COORDINATION_FILE:?Select the existing shared coordination file}"
: "${TEST_RUN_PREFIX:?Supply a unique resource prefix}"
[[ "$TEST_RUN_PREFIX" =~ ^[a-z0-9][a-z0-9-]+-$ ]]
[[ -f "$DEV_COORDINATION_FILE" && ! -L "$DEV_COORDINATION_FILE" ]]
[[ -d tests/output ]]

exec 9< "$DEV_COORDINATION_FILE"
flock -w 60 -E 73 9
source .devcontainer/host/setup.sh
session=$(mktemp -d "$repo/tests/output/${TEST_RUN_PREFIX}session.XXXXXX")
owner=$(basename "$session")
owner=${owner,,}
lab=
printf '%s\n' "$session"

finish() {
  local code=$?
  trap - EXIT INT TERM

  if [[ -z "$lab" ]]; then
    lab=$(podman --remote --url "$CONTAINER_HOST" ps -aq --no-trunc --filter "label=devcorator.overlay-profile-proof=$owner") || code=1
  fi

  if [[ -n "$lab" ]]; then
    podman --remote --url "$CONTAINER_HOST" stop "$lab" > "$session/development-stop.json" 2> "$session/development-stop.log" || code=1
    podman --remote --url "$CONTAINER_HOST" inspect "$lab" > "$session/development-final.json" || code=1
    jq -e --arg id "$lab" 'length == 1 and .[0].Id == $id and .[0].State.Running == false' "$session/development-final.json" > /dev/null || code=1
  fi

  git rev-parse HEAD > "$session/final-revision.txt" || code=1
  git status --porcelain=v1 --untracked-files=all > "$session/final-status.txt" || code=1
  date -u +%FT%TZ > "$session/finish.txt" || code=1
  printf 'result=%s output=%s development=%s\n' "$code" "$session" "$lab"
  exit "$code"
}

trap finish EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
date -u +%FT%TZ > "$session/start.txt"
git rev-parse HEAD > "$session/initial-revision.txt"
git status --porcelain=v1 --untracked-files=all > "$session/initial-status.txt"
podman --remote --url "$CONTAINER_HOST" ps -a --no-trunc --format json > "$session/subjects-before.json"
podman --remote --url "$CONTAINER_HOST" info > "$session/engine-info.txt"
jq --arg name "$owner" '.runArgs += ["--name="+$name]' .devcontainer/devcontainer.json > "$session/lab-config.json"
provider=(--workspace-folder "$repo" --docker-path "$repo/.devcontainer/host/startup-podman.sh" --docker-compose-path /usr/bin/false)
config=(--config "$repo/.devcontainer/devcontainer.json" --override-config "$session/lab-config.json")
labels=(--id-label "devcontainer.local_folder=$repo" --id-label "devcorator.overlay-profile-proof=$owner")
export DEV_PODMAN_EVENTS_SINCE
DEV_PODMAN_EVENTS_SINCE=$(date -u +%FT%TZ)

devcontainer up "${provider[@]}" "${config[@]}" "${labels[@]}" > "$session/up.json" 2> "$session/up.log" 9<&-
lab=$(jq -er '.containerId' "$session/up.json")
podman --remote --url "$CONTAINER_HOST" inspect "$lab" > "$session/development-initial.json"

if [[ $# == 0 ]]; then
  set -- bash -c 'set -euo pipefail; env -u OVERLAY_PROFILE_PROOF_DIR bash tests/container-checks.sh; bash tests/profile-runtime/exercise.sh -test.run "^TestProfileApplicationRuntime$"'
fi

printf '%q ' "$@" > "$session/command.txt"
printf '\n' >> "$session/command.txt"
devcontainer exec "${provider[@]}" "${config[@]}" --container-id "$lab" \
  env OVERLAY_PROFILE_PROOF_DIR="$session/proof" TEST_RUN_PREFIX="$owner" "$@" \
  > "$session/checks.log" 2>&1 9<&-
