#!/usr/bin/env bash
# Host-only bootstrap: container-scoped assertions run through CLI exec below.
set -euo pipefail

repo=$(realpath "$(dirname "${BASH_SOURCE[0]}")/../../..")
cd "$repo"
# shellcheck source=.devcontainer/host/setup.sh
source .devcontainer/host/setup.sh
shellcheck .devcontainer/*.sh .devcontainer/host/*.sh .devcontainer/tests/*.sh .devcontainer/tests/host/*.sh .devcontainer/tests/fixtures/sibling/*.sh
bash -n .devcontainer/host/setup.sh .devcontainer/check-ready.sh .devcontainer/dev-podman.sh
jq -e . .devcontainer/devcontainer.json >/dev/null
jq -e . .devcontainer/tests/fixtures/sibling/devcontainer.json >/dev/null
git diff --check
mkdir -p tests/output
run=$(mktemp -d "$repo/tests/output/${TEST_RUN_PREFIX:-devcorator}-environment.XXXXXX")
owner=$(basename "$run")
outer=
engine=(podman --remote --url "$CONTAINER_HOST")
provider=(--workspace-folder "$repo" --docker-path "$repo/.devcontainer/host/startup-podman.sh" --docker-compose-path /usr/bin/false)
labels=(--id-label "devcontainer.local_folder=$repo" --id-label "devcorator.verification=$owner")
jq --arg name "$owner-development" '.runArgs += ["--name="+$name]' .devcontainer/devcontainer.json > "$run/outer-config.json"
provider+=(--config "$repo/.devcontainer/devcontainer.json" --override-config "$run/outer-config.json")

finish() {
  local exit_code=$?
  trap - EXIT

  # Backstop Go cleanup when a catchable interruption terminates its test process.
  local id

  for id in $("${engine[@]}" ps -aq --filter "label=devcorator.smoke=$owner-sibling"); do
    "${engine[@]}" rm -f "$id" >/dev/null || exit_code=1
  done

  for id in $("${engine[@]}" images -q --no-trunc --filter "label=devcorator.fixture=$owner-sibling" --filter dangling=false); do
    "${engine[@]}" image rm --no-prune "$id" >/dev/null || exit_code=1
  done

  for id in $("${engine[@]}" ps -aq --filter "label=devcorator.sentinel=$owner-sibling"); do
    "${engine[@]}" rm "$id" >/dev/null || exit_code=1
  done

  # Recover only this invocation's subject if startup failed before returning JSON.
  if [[ -z "$outer" ]]; then
    outer=$("${engine[@]}" ps -aq --filter "label=devcorator.verification=$owner")
  fi

  if [[ -n "$outer" ]]; then
    "${engine[@]}" stop "$outer" >/dev/null || exit_code=1
    [[ $("${engine[@]}" inspect --format '{{.State.Status}}' "$outer") == exited ]] || exit_code=1
    printf 'Outer disposition: %s stopped-retained\n' "$outer"
  fi

  printf 'Verification output: %s\n' "$run"
  exit "$exit_code"
}

trap finish EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
printf 'Outer subject: workspace=%s config=.devcontainer/devcontainer.json initial=absent owner=%s final=stopped-retained\n' "$repo" "$owner"
export DEV_PODMAN_EVENTS_SINCE
DEV_PODMAN_EVENTS_SINCE=$(date -u +%FT%TZ)
printf 'Startup events since: %s\n' "$DEV_PODMAN_EVENTS_SINCE"
timeout --signal=TERM --kill-after=10s 300s devcontainer up "${provider[@]}" "${labels[@]}" --log-level trace > "$run/outer-up.json" 2> "$run/outer-up.log"
outer=$(jq -er '.containerId' "$run/outer-up.json")
printf 'Outer ID: %s\n' "$outer"
[[ $("${engine[@]}" inspect --format '{{index .Config.Labels "devcorator.verification"}}' "$outer") == "$owner" ]]
[[ $("${engine[@]}" exec "$outer" id -u) == "$DEV_UID" ]]
[[ $("${engine[@]}" exec "$outer" id -g) == "$DEV_GID" ]]
"${engine[@]}" inspect "$outer" | jq '.[0] | {Id,Image,Mounts,User:.Config.User}' > "$run/outer-identity.json"
jq -e --arg repo "$repo" --arg socket "$DEV_PODMAN_SOCKET" \
  '(.Mounts | length) == 2 and any(.Mounts[]; .Source == $repo and .Destination == $repo) and any(.Mounts[]; .Source == $socket and .Destination == "/run/podman/podman.sock" and .RW == false)' \
  "$run/outer-identity.json" >/dev/null
before=$(stat -c '%a %u:%g' "$DEV_PODMAN_SOCKET")
base_image=$("${engine[@]}" inspect --format '{{.Image}}' "$outer")
devcontainer exec "${provider[@]}" "${labels[@]}" env DEV_TEST_OUTPUT="$run" DEV_TEST_OWNER="$owner" DEV_TEST_BASE_IMAGE="$base_image" \
  go test -count=1 -v ./.devcontainer/tests | tee "$run/environment-tests.log"
devcontainer exec "${provider[@]}" "${labels[@]}" bash .devcontainer/tests/container-source-checks.sh

if "${engine[@]}" exec --user 65534:65534 "$outer" dev-podman info > "$run/inaccessible-socket.log" 2>&1; then
  printf 'Inaccessible socket incorrectly accepted.\n' >&2
  exit 1
fi

grep -F 'Podman socket unavailable:' "$run/inaccessible-socket.log"
grep -F 'do not broaden permissions' "$run/inaccessible-socket.log"
[[ $(stat -c '%a %u:%g' "$DEV_PODMAN_SOCKET") == "$before" ]]
printf 'FAILURE: inaccessible socket rejected; host ownership/mode unchanged (%s).\n' "$before"
