#!/usr/bin/env bash
# Host-only bootstrap: container-scoped assertions run through CLI exec below.
set -euo pipefail

repo=$(realpath "$(dirname "${BASH_SOURCE[0]}")/../../..")
cd "$repo"
# shellcheck source=.devcontainer/host/setup.sh
source .devcontainer/host/setup.sh
shellcheck .devcontainer/*.sh .devcontainer/host/*.sh .devcontainer/tests/*.sh .devcontainer/tests/host/*.sh .devcontainer/tests/fixtures/sibling/*.sh
bash tests/startup/arguments.sh

for script in .devcontainer/*.sh .devcontainer/host/*.sh tests/startup/*.sh tests/startup/fixtures/podman; do
  bash -n "$script"
done

jq -e . .devcontainer/devcontainer.json >/dev/null
jq -e . .devcontainer/tests/fixtures/sibling/devcontainer.json >/dev/null
git diff --check

mkdir -p tests/output
run=$(mktemp -d "$repo/tests/output/${TEST_RUN_PREFIX:-devcorator}-environment.XXXXXX")
owner=${DEV_TEST_OWNER:-$(basename "$run")}
lab=
engine=(podman --remote --url "$CONTAINER_HOST")
provider=(--workspace-folder "$repo" --docker-path "$repo/.devcontainer/host/startup-podman.sh" --docker-compose-path /usr/bin/false)
labels=(--id-label "devcontainer.local_folder=$repo" --id-label "devcorator.verification=$owner")

jq --arg name "$owner-development" '.runArgs += ["--name="+$name]' .devcontainer/devcontainer.json > "$run/lab-config.json"
provider+=(--config "$repo/.devcontainer/devcontainer.json" --override-config "$run/lab-config.json")

finish() {
  local exit_code=$?
  trap - EXIT

  # Backstop Go cleanup when a catchable interruption terminates its test process.
  local id ids

  ids=$("${engine[@]}" ps -aq --filter "label=devcorator.smoke=$owner-sibling") || exit_code=1

  for id in $ids; do
    "${engine[@]}" rm -f "$id" >/dev/null || exit_code=1
  done

  ids=$("${engine[@]}" images -q --no-trunc --filter "label=devcorator.fixture=$owner-sibling" --filter dangling=false) || exit_code=1

  for id in $ids; do
    "${engine[@]}" image rm --no-prune "$id" >/dev/null || exit_code=1
  done

  ids=$("${engine[@]}" ps -aq --filter "label=devcorator.sentinel=$owner-sibling") || exit_code=1

  for id in $ids; do
    "${engine[@]}" rm "$id" >/dev/null || exit_code=1
  done

  # Recover only this invocation's subject if startup failed before returning JSON.
  if [[ -z "$lab" ]]; then
    lab=$("${engine[@]}" ps -aq --filter "label=devcorator.verification=$owner") || exit_code=1
  fi

  if [[ -n "$lab" ]]; then
    "${engine[@]}" stop "$lab" >/dev/null || exit_code=1
    [[ $("${engine[@]}" inspect --format '{{.State.Status}}' "$lab") == exited ]] || exit_code=1
    printf 'Physical-host-verified development subject: %s stopped-retained\n' "$lab"
  fi

  printf 'Verification output: %s\n' "$run"
  exit "$exit_code"
}

trap finish EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

printf 'Development subject: workspace=%s canonical=.devcontainer/devcontainer.json override=%s initial=absent owner=%s\n' "$repo" "$run/lab-config.json" "$owner"
export DEV_PODMAN_EVENTS_SINCE
DEV_PODMAN_EVENTS_SINCE=$(date -u +%FT%TZ)
printf 'Startup events since: %s\n' "$DEV_PODMAN_EVENTS_SINCE"
timeout --signal=TERM --kill-after=10s 300s devcontainer up "${provider[@]}" "${labels[@]}" --log-level trace > "$run/lab-up.json" 2> "$run/lab-up.log"
lab=$(jq -er '.containerId' "$run/lab-up.json")
printf 'Development subject ID: %s\n' "$lab"
[[ $("${engine[@]}" inspect --format '{{index .Config.Labels "devcorator.verification"}}' "$lab") == "$owner" ]]
[[ $(devcontainer exec "${provider[@]}" "${labels[@]}" id -u) == "$DEV_UID" ]]
[[ $(devcontainer exec "${provider[@]}" "${labels[@]}" id -g) == "$DEV_GID" ]]
"${engine[@]}" inspect "$lab" | jq '.[0] | {Id,Image,Mounts,User:.Config.User}' > "$run/lab-identity.json"
jq -e --arg repo "$repo" --arg socket "$DEV_PODMAN_SOCKET" \
  '(.Mounts | length) == 4 and any(.Mounts[]; .Source == $repo and .Destination == $repo) and any(.Mounts[]; .Source == $socket and .Destination == "/run/podman/podman.sock" and .RW == false) and
   any(.Mounts[]; .Type == "volume" and .Name == "devcorator-go-modules" and .Destination == "/home/nonroot/go/pkg/mod" and .RW) and
   any(.Mounts[]; .Type == "volume" and .Name == "devcorator-go-build-v1" and .Destination == "/home/nonroot/.cache/go-build" and .RW)' \
  "$run/lab-identity.json" >/dev/null

before=$(stat -c '%a %u:%g' "$DEV_PODMAN_SOCKET")
base_image=$("${engine[@]}" inspect --format '{{.Image}}' "$lab")
bash tests/startup/events.sh "$base_image"

devcontainer exec "${provider[@]}" "${labels[@]}" env DEV_TEST_OUTPUT="$run" DEV_TEST_OWNER="$owner" DEV_TEST_BASE_IMAGE="$base_image" \
  go test -count=1 -v ./.devcontainer/tests | tee "$run/environment-tests.log"
devcontainer exec "${provider[@]}" "${labels[@]}" bash .devcontainer/tests/container-source-checks.sh

# Deliberately bypass the configured remote user to test engine-specific socket rejection.
if "${engine[@]}" exec --user 65534:65534 "$lab" dev-podman info > "$run/inaccessible-socket.log" 2>&1; then
  printf 'Inaccessible socket incorrectly accepted.\n' >&2
  exit 1
fi

grep -F 'Podman socket unavailable:' "$run/inaccessible-socket.log"
grep -F 'do not broaden permissions' "$run/inaccessible-socket.log"
[[ $(stat -c '%a %u:%g' "$DEV_PODMAN_SOCKET") == "$before" ]]
printf 'FAILURE: inaccessible socket rejected; host ownership/mode unchanged (%s).\n' "$before"
