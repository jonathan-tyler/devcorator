#!/usr/bin/env bash
# Host-only: bootstrap canonical tooling, then verify local native Feature metadata.
set -euo pipefail

repo=$(realpath "$(dirname "${BASH_SOURCE[0]}")/../../..")
cd "$repo"
# shellcheck source=.devcontainer/host/setup.sh
source .devcontainer/host/setup.sh
lock=${DEV_COORDINATION_FILE:?Supply the existing shared scheduling file}
[[ -f "$lock" && ! -L "$lock" ]]
exec 9< "$lock"
flock -w "${DEV_COORDINATION_WAIT:-60}" -E 73 9
lock_identity=$(stat -Lc '%d:%i %a %u:%g %s %Y' "$lock")
revision=$(git rev-parse HEAD)
[[ -z $(git status --porcelain=v1 --untracked-files=all) ]]
mkdir -p tests/output
run=$(mktemp -d "$repo/tests/output/${TEST_RUN_PREFIX:-devcorator-local-metadata-}host.XXXXXX")
owner=$(basename "$run")
owner=${owner,,}
lab=
engine=(podman --remote --url "$CONTAINER_HOST")
provider=(--workspace-folder "$repo" --config "$repo/.devcontainer/devcontainer.json"
  --override-config "$run/lab-config.json" --docker-path "$repo/.devcontainer/host/startup-podman.sh"
  --docker-compose-path /usr/bin/false)
labels=(--id-label "devcontainer.local_folder=$repo" --id-label "devcorator.metadata-proof=$owner")

existing=$("${engine[@]}" ps -aq --no-trunc --filter "label=devcorator.metadata-proof=$owner")
[[ -z "$existing" ]]
jq --arg owner "$owner" '.runArgs += ["--name="+$owner+"-development"]' \
  .devcontainer/devcontainer.json > "$run/lab-config.json"
printf 'revision=%s\nworkspace=%s\nconfig=%s\nowner=%s\ninitial=absent\n' \
  "$revision" "$repo" "$repo/.devcontainer/devcontainer.json" "$owner" > "$run/identity.txt"
date -u +%FT%TZ > "$run/start.txt"

finish() {
  local exit_code=$?
  local id ids remaining
  trap - EXIT

  # Recover only this invocation's owner label after a partially completed startup.
  if [[ -z "$lab" ]]; then
    lab=$("${engine[@]}" ps -aq --no-trunc --filter "label=devcorator.metadata-proof=$owner") || exit_code=1
  fi

  # Disposable targets and retained development shutdown have separate records.
  ids=$("${engine[@]}" ps -aq --no-trunc --filter "label=devcorator.test-consumer=$owner") || exit_code=1

  for id in $ids; do
    "${engine[@]}" rm -f "$id" 9<&- >> "$run/disposable-cleanup.txt" || exit_code=1
    remaining=$("${engine[@]}" ps -aq --no-trunc --filter "id=$id") || exit_code=1
    [[ -z "$remaining" ]] || exit_code=1
  done

  if [[ -n "$lab" && "$lab" != *$'\n'* ]]; then
    if [[ $("${engine[@]}" inspect --format '{{index .Config.Labels "devcorator.metadata-proof"}}' "$lab") == "$owner" ]]; then
      "${engine[@]}" stop --time 10 "$lab" 9<&- > "$run/development-stop.txt" || exit_code=1
      "${engine[@]}" inspect --format '{{.Id}} {{.State.Status}}' "$lab" > "$run/development-final.txt" || exit_code=1
      [[ $("${engine[@]}" inspect --format '{{.State.Status}}' "$lab") == exited ]] || exit_code=1
    else
      printf 'Development ownership mismatch; refusing shutdown: %s\n' "$lab" >&2
      exit_code=1
    fi
  elif [[ -n "$lab" ]]; then
    printf 'Ambiguous development IDs; refusing shutdown: %s\n' "$lab" >&2
    exit_code=1
  fi

  [[ $(stat -Lc '%d:%i %a %u:%g %s %Y' "$lock") == "$lock_identity" ]] || exit_code=1
  date -u +%FT%TZ > "$run/finish.txt" || exit_code=1
  printf '%s\n' "$exit_code" > "$run/exit-code.txt"
  printf 'Local metadata verification: %s; exit=%s\n' "$run" "$exit_code"
  exit "$exit_code"
}

trap finish EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
export DEV_PODMAN_EVENTS_SINCE
DEV_PODMAN_EVENTS_SINCE=$(date -u +%FT%TZ)
timeout --signal=TERM --kill-after=10s 900s devcontainer up "${provider[@]}" "${labels[@]}" \
  > "$run/up.json" 2> "$run/up.log" 9<&-
lab=$(jq -er '.containerId' "$run/up.json")
printf '%s\n' "$lab" > "$run/development-id.txt"
"${engine[@]}" inspect "$lab" | jq '.[0] | {Id,Image,Mounts,User:.Config.User,
  Security:.HostConfig | {Privileged,SecurityOpt,Memory,NanoCpus,PidsLimit,UsernsMode}}' > "$run/development-identity.json"
jq -e --arg repo "$repo" --arg socket "$DEV_PODMAN_SOCKET" \
  '(.Mounts | length) == 2 and .User == "nonroot" and .Security.Privileged == false and
   any(.Mounts[]; .Source == $repo and .Destination == $repo and .RW) and
   any(.Mounts[]; .Source == $socket and .Destination == "/run/podman/podman.sock" and .RW == false)' \
  "$run/development-identity.json" > /dev/null
entry=(devcontainer exec "${provider[@]}" --container-id "$lab")
[[ $("${entry[@]}" pwd 9<&-) == "$repo" ]]
[[ $("${entry[@]}" id -u 9<&-) == "$DEV_UID" ]]
[[ $("${entry[@]}" id -g 9<&-) == "$DEV_GID" ]]

date -u +%FT%TZ > "$run/checks-start.txt"
"${entry[@]}" bash tests/container-checks.sh > "$run/checks.log" 2>&1 9<&-
"${entry[@]}" shellcheck -x tests/native-cli/host/verify-metadata.sh tests/native-cli/fixture/local-metadata/install.sh \
  > "$run/shellcheck.log" 2>&1 9<&-
date -u +%FT%TZ > "$run/checks-finish.txt"
date -u +%FT%TZ > "$run/native-start.txt"
"${entry[@]}" env DEVCORATOR_LIVE=1 "FEATURE_OUTPUT=$run" "FEATURE_OWNER=$owner" \
  go test -count=1 -v -timeout=30m -run '^TestNativeMetadata$' ./tests/native-cli "$@" \
  > "$run/native.log" 2>&1 9<&-
date -u +%FT%TZ > "$run/native-finish.txt"
[[ $(git rev-parse HEAD) == "$revision" ]]
[[ -z $(git status --porcelain=v1 --untracked-files=all) ]]
printf 'revision=%s\nworktree=clean\n' "$revision" > "$run/verified.txt"
