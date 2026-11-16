#!/usr/bin/env bash
# Host-only: isolate the provider from the real engine and shell startup hooks.
set -euo pipefail
repo=$(realpath "$(dirname "${BASH_SOURCE[0]}")/../..")

mkdir -p "$repo/tests/output"

run=$(mktemp -d "$repo/tests/output/startup-arguments.XXXXXX")
provider=$repo/.devcontainer/host/startup-podman.sh
fixture_path=$repo/tests/startup/fixtures:/usr/bin:/bin

invoke() {
  env -i PATH="$fixture_path" STARTUP_ARGUMENTS="$run/arguments" \
    /bin/bash "$provider" "$@" || return "$?"
  mapfile -d '' -t actual < "$run/arguments"
}

before=$(date -u +%s%N)
invoke events --format json --filter event=start --filter 'label=example=a b'
after=$(date -u +%s%N)
[[ ${#actual[@]} == 9 && ${actual[0]} == events && ${actual[1]} == --since ]]
bound=$(date -u -d "${actual[2]}" +%s%N)
[[ "$bound" -ge "$before" && "$bound" -le "$after" ]]
[[ ${actual[*]:3} == '--format json --filter event=start --filter label=example=a b' ]]

for args in '--since=2026-01-01T00:00:00Z' '--until=2026-01-02T00:00:00Z'; do
  invoke events "$args" --format json
  [[ ${#actual[@]} == 4 && ${actual[1]} == "$args" ]]
done

for bound_name in --since --until; do
  invoke events "$bound_name" '2026-01-01T00:00:00Z' --format json
  [[ ${#actual[@]} == 5 && ${actual[1]} == "$bound_name" && ${actual[2]} == '2026-01-01T00:00:00Z' ]]
done

invoke inspect 'subject with spaces' --format '{{.State.Status}}'
[[ ${#actual[@]} == 4 && ${actual[0]} == inspect && ${actual[1]} == 'subject with spaces' && ${actual[3]} == '{{.State.Status}}' ]]
ln -s "$provider" "$run/provider-link"
provider=$run/provider-link
invoke events --format json --filter event=start
[[ ${#actual[@]} == 7 && ${actual[0]} == events && ${actual[1]} == --since && ${actual[6]} == event=start ]]
printf 'Provider arguments: invocation bound, explicit bounds, filters and non-event calls pass.\n'
