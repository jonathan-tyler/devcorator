#!/usr/bin/env bash
# Host-only: caller serializes engine operations; use a canonical development image.
set -euo pipefail
repo=$(realpath "$(dirname "${BASH_SOURCE[0]}")/../..")
image=${1:?Pass the independently built development image ID}

mkdir -p "$repo/tests/output"

run=$(mktemp -d "$repo/tests/output/startup-stream.XXXXXX")
owner=${TEST_RUN_PREFIX:-devcorator}-$(basename "$run")
engine=$(command -v podman)
fixture_path=$repo/tests/startup/fixtures:/usr/bin:/bin
id=
pids=()

finish() {
  local code=$?
  trap - EXIT
  local pid

  for pid in "${pids[@]}"; do
    kill "$pid" 2>/dev/null || true
    wait "$pid" 2>/dev/null || true
  done

  if [[ -n "$id" ]]; then
    "$engine" stop "$id" >/dev/null || code=1
    [[ $("$engine" inspect --format '{{.State.Status}}' "$id") == exited ]] || code=1
    printf 'Event subject: %s stopped-retained\n' "$id"
  fi

  printf 'Startup stream output: %s; exit=%s\n' "$run" "$code"
  exit "$code"
}

trap finish EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
printf 'Event subject: workspace=%s config=direct-stream-probe initial=absent owner=%s\n' "$repo" "$owner"
id=$("$engine" create --name "$owner" --label "devcorator.startup-test=$owner" \
  --userns=keep-id --cpus=1 --memory=128m --pids-limit=128 \
  --security-opt=no-new-privileges --entrypoint /bin/sleep "$image" infinity)

printf 'Event subject ID: %s\n' "$id"
since=$(date -u +%Y-%m-%dT%H:%M:%S.%NZ)
timeout 6s env -i PATH="$fixture_path" STARTUP_ARGUMENTS="$run/default-args" \
  STARTUP_RELEASE="$run/release" STARTUP_ENGINE="$engine" \
  /bin/bash "$repo/tests/startup/fixtures/podman" events --format json \
  --filter event=start --filter "container=$id" > "$run/default.jsonl" &
pids+=("$!")
timeout 6s env -i PATH="$fixture_path" STARTUP_ARGUMENTS="$run/provider-args" \
  STARTUP_RELEASE="$run/release" STARTUP_ENGINE="$engine" \
  /bin/bash "$repo/.devcontainer/host/startup-podman.sh" events --format json \
  --filter event=start --filter "container=$id" > "$run/provider.jsonl" &
pids+=("$!")

for ((attempt=0; attempt<200; attempt++)); do
  if [[ -s "$run/default-args" && -s "$run/provider-args" ]]; then
    break
  fi

  sleep 0.01
done

[[ -s "$run/default-args" && -s "$run/provider-args" ]]
"$engine" start "$id"
until=$(date -u +%Y-%m-%dT%H:%M:%S.%NZ)
"$engine" events --since "$since" --until "$until" --format json \
  --filter event=start --filter "container=$id" > "$run/history.jsonl"
: > "$run/release"

for pid in "${pids[@]}"; do
  wait "$pid" || [[ $? == 124 ]]
done

pids=()
[[ ! -s "$run/default.jsonl" ]]
jq -se --arg id "$id" --arg owner "$owner" \
  'length == 1 and .[0].ID == $id and .[0].Status == "start" and .[0].Type == "container" and .[0].Attributes["devcorator.startup-test"] == $owner and .[0].timeNano > 0' \
  "$run/provider.jsonl" >/dev/null
# Compare real event identity and the CLI-matching owner, not enriched image/exit metadata.
start_event='{ID,Image,Name,Status,time,timeNano,Type,owner:.Attributes["devcorator.startup-test"]}'
jq -S "$start_event" "$run/history.jsonl" > "$run/history-start.json"
jq -S "$start_event" "$run/provider.jsonl" > "$run/provider-start.json"
diff "$run/history-start.json" "$run/provider-start.json"
printf 'Real start during subscription opening: default misses; provider returns matching real event.\n'
