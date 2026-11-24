#!/usr/bin/env bash
# Host-only: launch the canonical lab with one existing, read-only coordination file.
set -euo pipefail

repo=$(realpath "$(dirname "${BASH_SOURCE[0]}")/../../..")
cd "$repo"
# shellcheck source=.devcontainer/host/setup.sh
source .devcontainer/host/setup.sh
lock=${DEV_COORDINATION_FILE:?Select an existing coordination file with DEV_COORDINATION_FILE}

if [[ ! -f "$lock" || -L "$lock" || ! -r "$lock" ]]; then
  printf 'Expected an existing readable regular coordination file, not a symlink.\n' >&2
  exit 1
fi

lock=$(realpath -e "$lock")

if [[ "$lock" == *','* || "$lock" == *$'\n'* ]]; then
  printf 'Coordination file path cannot contain commas or newlines in mount syntax.\n' >&2
  exit 1
fi

# Read-only open never creates or truncates the externally owned file.
exec 9< "$lock"
# Only initial environment scheduling waits; the actual contention probes never wait.
flock -w 60 -E 73 9
printf 'Host acquired existing slot for environment build/start: %s\n' "$lock"
original=$(stat -Lc '%d:%i %a %u:%g %s' /proc/self/fd/9)
[[ $(stat -Lc '%d:%i %a %u:%g %s' "$lock") == "$original" ]]

mkdir -p tests/output
run=$(mktemp -d "$repo/tests/output/${TEST_RUN_PREFIX:-devcorator}-coordination.XXXXXX")
owner=$(basename "$run")
lab=
holder_pid=
engine=(podman --remote --url "$CONTAINER_HOST")
provider=(--workspace-folder "$repo" --config "$repo/.devcontainer/devcontainer.json"
  --override-config "$run/lab-config.json" --docker-path "$repo/.devcontainer/host/startup-podman.sh"
  --docker-compose-path /usr/bin/false)

labels=(--id-label "devcontainer.local_folder=$repo" --id-label "devcorator.verification=$owner")
jq --arg name "$owner-development" --arg lock "$lock" \
  '.runArgs += ["--name="+$name] | .mounts += ["source="+$lock+",target=/run/dev-coordination.lock,type=bind,readonly"]' \
  .devcontainer/devcontainer.json > "$run/lab-config.json"

finish() {
  local exit_code=$?
  local recovered=
  local final_state=absent
  trap - EXIT

  # Recover only the unique subject created by this invocation, never a workspace match.
  if [[ -z "$lab" ]]; then
    recovered=$("${engine[@]}" ps -aq --no-trunc --filter "label=devcorator.verification=$owner") || exit_code=1
    lab=$recovered
  fi

  if [[ -n "$lab" && "$lab" != *$'\n'* ]]; then
    "${engine[@]}" stop --time 10 "$lab" 9<&- > "$run/lab-stop.txt" || exit_code=1
    "${engine[@]}" inspect --format '{{.Id}} {{.State.Status}}' "$lab" > "$run/lab-final.txt" || exit_code=1
    final_state=$("${engine[@]}" inspect --format '{{.State.Status}}' "$lab") || exit_code=1
    [[ "$final_state" == exited ]] || exit_code=1
  elif [[ -n "$lab" ]]; then
    printf 'Ambiguous owned subject IDs; refusing cleanup: %s\n' "$lab" >&2
    exit_code=1
  fi

  if [[ -n "$holder_pid" ]]; then
    if ! wait "$holder_pid" && [[ "$exit_code" == 0 ]]; then
      exit_code=1
    fi
  fi

  flock -u 9 || exit_code=1
  [[ $(stat -Lc '%d:%i %a %u:%g %s' "$lock") == "$original" ]] || exit_code=1
  printf 'Development subject: %s final=%s retained\nVerification output: %s\n' "$lab" "$final_state" "$run"
  exit "$exit_code"
}

trap finish EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

printf 'Development subject: workspace=%s config=%s initial=absent owner=%s\n' "$repo" "$run/lab-config.json" "$owner"
export DEV_PODMAN_EVENTS_SINCE
DEV_PODMAN_EVENTS_SINCE=$(date -u +%FT%TZ)
timeout --signal=TERM --kill-after=10s 300s devcontainer up "${provider[@]}" "${labels[@]}" \
  > "$run/lab-up.json" 2> "$run/lab-up.log" 9<&-
lab=$(jq -er '.containerId' "$run/lab-up.json")
printf 'Development subject ID: %s\n' "$lab"
[[ $("${engine[@]}" inspect --format '{{index .Config.Labels "devcorator.verification"}}' "$lab") == "$owner" ]]
entry=(devcontainer exec "${provider[@]}" --container-id "$lab")

"${engine[@]}" inspect "$lab" | jq '.[0] | {Id,Image,Mounts,User:.Config.User,WorkingDir:.Config.WorkingDir,
  Security:.HostConfig | {Privileged,SecurityOpt,CapAdd,Memory,NanoCpus,PidsLimit,UsernsMode}}' > "$run/lab-identity.json"
jq -e --arg repo "$repo" --arg socket "$DEV_PODMAN_SOCKET" --arg lock "$lock" \
  '(.Mounts | length) == 5 and
   any(.Mounts[]; .Type == "volume" and .Name == "devcorator-go-modules" and .Destination == "/home/nonroot/go/pkg/mod" and .RW) and
   any(.Mounts[]; .Type == "volume" and .Name == "devcorator-go-build-v1" and .Destination == "/home/nonroot/.cache/go-build" and .RW) and
  any(.Mounts[]; .Source == $repo and .Destination == $repo and .RW) and
  any(.Mounts[]; .Source == $socket and .Destination == "/run/podman/podman.sock" and .RW == false) and
  any(.Mounts[]; .Source == $lock and .Destination == "/run/dev-coordination.lock" and .RW == false) and
  .User == "nonroot" and .Security.Privileged == false' "$run/lab-identity.json" >/dev/null

[[ $("${entry[@]}" pwd 9<&-) == "$repo" ]]
[[ $("${entry[@]}" id -u 9<&-) == "$DEV_UID" ]]
[[ $("${entry[@]}" id -g 9<&-) == "$DEV_GID" ]]
"${entry[@]}" bash -c 'set -euo pipefail; id; pwd; dev-environment-check; go version; gopls version; devcontainer --version; flock --version; dev-podman version' \
  9<&- > "$run/lab-tools.txt"
lab_object=$("${entry[@]}" stat -Lc '%d:%i %a %u:%g %s' /run/dev-coordination.lock 9<&-)
[[ "$lab_object" == "$original" ]]
printf 'Same object: host=%s lab=%s\n' "$original" "$lab_object"

# A distinct in-lab descriptor must lose to the host's existing acquisition.
if "${entry[@]}" bash -c 'exec 9< /run/dev-coordination.lock; flock -n -E 73 9' 9<&-; then
  printf 'Lab incorrectly acquired the host-held slot.\n' >&2
  exit 1
else
  contender_code=$?
  [[ "$contender_code" == 73 ]]
fi

printf 'Host holder -> lab contender: refused (73).\n'

# Prepare entry before release so CLI startup does not leave a large scheduling gap.
# Stdin requests acquisition and release; each acquisition remains nonblocking.
coproc LAB_HOLDER {
  # These variables belong to the in-container shell, not this host shell.
  # shellcheck disable=SC2016
  "${entry[@]}" bash -c '
    set -euo pipefail
    exec 9< /run/dev-coordination.lock
    printf "ready\n"
    read -r -t 30 request
    [[ "$request" == acquire ]]

    if flock -n -E 73 9; then
      printf "acquired\n"
      read -r -t 30 release
      [[ "$release" == release ]]
    else
      code=$?
      printf "refused:%s\n" "$code"
      exit "$code"
    fi' 9<&-
}

holder_pid=$LAB_HOLDER_PID
read -r -t 30 ready <&"${LAB_HOLDER[0]}"
[[ "$ready" == ready ]]
flock -u 9
printf 'Host released slot after environment startup and contention check.\n'
printf 'acquire\n' >&"${LAB_HOLDER[1]}"
read -r -t 30 acquired <&"${LAB_HOLDER[0]}"

if [[ "$acquired" == refused:73 ]]; then
  printf 'Another participant acquired the released slot; verification deferred (73).\n' >&2
  exit 73
fi

[[ "$acquired" == acquired ]]
printf 'Lab acquired after host release.\n'

if flock -n -E 73 9; then
  printf 'Host incorrectly acquired the lab-held slot.\n' >&2
  exit 1
else
  contender_code=$?
  [[ "$contender_code" == 73 ]]
fi

printf 'Lab holder -> host contender: refused (73).\n'
printf 'release\n' >&"${LAB_HOLDER[1]}"
wait "$holder_pid"
holder_pid=
flock -n -E 73 9
printf 'Host acquired after lab release.\n'
flock -u 9
"${entry[@]}" bash -c 'set -euo pipefail; exec 9< /run/dev-coordination.lock; flock -n -E 73 9' 9<&-
printf 'Lab reacquired after final host release.\n'
[[ $(stat -Lc '%d:%i %a %u:%g %s' "$lock") == "$original" ]]
printf 'PASS: exact lab entry, same read-only file, bidirectional exclusion and release.\n'
