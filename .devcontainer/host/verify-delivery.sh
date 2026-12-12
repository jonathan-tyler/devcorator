#!/usr/bin/env bash
# Host bootstrap, exact-ID entry, and shutdown for the application delivery workload.
set -euo pipefail

repo=$(realpath "$(dirname "${BASH_SOURCE[0]}")/../..")
cd "$repo"
revision=${1:-}
run_name=${2:-}

if [[ $# != 2 || ! $revision =~ ^[0-9a-f]{40}$ || ! $run_name =~ ^delivery[.-][a-zA-Z0-9._-]+$ ]]; then
  printf 'Usage: bash %s FULL_COMMIT_ID delivery.NEW_RUN_NAME\n' "$0" >&2
  exit 2
fi

if [[ -n ${DEV_COORDINATION_FILE:-} ]]; then
  [[ -f $DEV_COORDINATION_FILE && ! -L $DEV_COORDINATION_FILE && -r $DEV_COORDINATION_FILE ]]
  exec 9< "$DEV_COORDINATION_FILE"
  flock -w 60 -E 73 9
fi

# shellcheck source=.devcontainer/host/setup.sh
source .devcontainer/host/setup.sh
mkdir -p tests/output
output=$repo/tests/output/$run_name
mkdir -- "$output"
session=$(mktemp -d "$output/lab.XXXXXX")
owner=${session##*/}
lab=
existing=$(podman ps -aq --filter "label=devcorator.delivery=$owner")
[[ -z $existing ]]
provider=(--workspace-folder "$repo" --config "$repo/.devcontainer/devcontainer.json"
  --docker-path "$repo/.devcontainer/host/startup-podman.sh" --docker-compose-path /usr/bin/false)

shutdown() {
  local state

  if [[ -z $lab ]]; then
    lab=$(podman ps -aq --no-trunc --filter "label=devcorator.delivery=$owner") || return "$?"
  fi

  if [[ -z $lab ]]; then
    return 0
  fi

  [[ $lab =~ ^[a-f0-9]{64}$ ]] || return 1
  [[ $(podman inspect --format '{{index .Config.Labels "devcorator.delivery"}}' "$lab") == "$owner" ]] || return 1
  podman stop "$lab" 9<&- >/dev/null || return "$?"
  state=$(podman inspect --format '{{.State.Status}}' "$lab") || return "$?"
  printf 'Delivery lab: %s %s (retained)\n' "$lab" "$state" | tee "$output/lab-final.txt" || return "$?"
  [[ $state == exited ]]
}

finish() {
  local code=$?

  trap - EXIT

  if ! shutdown; then
    printf 'Delivery lab shutdown unverified: owner=%s id=%s\n' "$owner" "$lab" >&2
    code=1
  fi

  exit "$code"
}

trap finish EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

export DEV_PODMAN_EVENTS_SINCE
DEV_PODMAN_EVENTS_SINCE=$(date -u +%FT%TZ)
printf 'Delivery lab: workspace=%s config=.devcontainer/devcontainer.json initial=absent owner=%s\n' "$repo" "$owner"

if ! timeout --kill-after=15s 600s devcontainer up "${provider[@]}" \
  --id-label "devcontainer.local_folder=$repo" --id-label "devcorator.delivery=$owner" \
  > "$output/up.json" 2> "$output/up.log" 9<&-; then
  printf 'Development lab bootstrap failed; see %s/up.log\n' "$output" >&2
  exit 1
fi

lab=$(jq -er 'select(.outcome == "success") | .containerId' "$output/up.json")
printf 'Delivery lab ID: %s\n' "$lab"
podman inspect "$lab" | jq -e --arg repo "$repo" --arg socket "$DEV_PODMAN_SOCKET" \
  '.[0] | .State.Running
    and any(.Mounts[]; .Source == $repo and .Destination == $repo and .RW)
    and any(.Mounts[]; .Source == $socket and .Destination == "/run/podman/podman.sock" and (.RW | not))' \
  > "$output/mount-check.json"

podman exec --user nonroot --workdir "$repo" "$lab" timeout --kill-after=30s 1800s \
  bash tests/delivery/verify.sh all "$output" "$revision" "$lab" 9<&- 2>&1 | tee "$output/workload.log" || {
  pipeline_statuses=("${PIPESTATUS[@]}")
  workload_exit=${pipeline_statuses[0]}
  logger_exit=${pipeline_statuses[1]}

  # Diagnostics must not replace the recorded pipeline exits if stderr is unavailable.
  if (( logger_exit != 0 )); then
    printf 'Delivery log writer failed (exit %s): %s/workload.log\n' "$logger_exit" "$output" >&2 || :
  fi

  if (( workload_exit != 0 )); then
    printf 'Delivery workload failed (exit %s)\n' "$workload_exit" >&2 || :
    exit "$workload_exit"
  fi

  exit "$logger_exit"
}

shutdown
trap - EXIT INT TERM

if [[ -n ${GITHUB_OUTPUT:-} ]]; then
  printf 'verified=true\n' >> "$GITHUB_OUTPUT"
fi

printf 'Verified delivery artifact: %s/artifact\n' "$output"
