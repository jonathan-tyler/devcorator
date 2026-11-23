#!/usr/bin/env bash
# Physical-host orchestration; retain and independently stop owned development subjects.
set -euo pipefail

repo=$(realpath "$(dirname "${BASH_SOURCE[0]}")/../../..")
cd "$repo"
# shellcheck source=.devcontainer/host/setup.sh
source .devcontainer/host/setup.sh
: "${DEV_COORDINATION_FILE:?Supply an existing scheduling file}"
[[ -f "$DEV_COORDINATION_FILE" && ! -L "$DEV_COORDINATION_FILE" ]]
mkdir -p tests/output
run=$(mktemp -d "$repo/tests/output/${PROJECT_ENTRY_PREFIX:-devcorator-project-entry-}host.XXXXXX")
owner=$(basename "$run")
export FEATURE_TEST_PREFIX=$owner-
stat -Lc '%d:%i %a %u:%g %s %Y' "$DEV_COORDINATION_FILE" > "$run/coordination-before.txt"

finish() {
  local exit_code=$?
  local fixture fixture_owner ids id
  local fixtures=("$repo/tests/output/$owner-publication."*)
  trap - EXIT

  if [[ ${#fixtures[@]} == 1 && -d ${fixtures[0]} ]]; then
    fixture=${fixtures[0]}
    fixture_owner=$(basename "$fixture") || exit 1
    fixture_owner=${fixture_owner,,}
    exec 9< "$DEV_COORDINATION_FILE"
    flock -w 60 -E 73 9 || exit 73
    ids=$(jq -r 'if type == "array" then .[] else error("Invalid subject record") end' \
      "$fixture/development-subjects.json") || exit 1

    for id in $ids; do
      podman inspect "$id" | jq -e --arg id "$id" --arg owner "$fixture_owner" \
        --arg repo "$repo" --arg config "$repo/.devcontainer/devcontainer.json" \
        'length == 1 and .[0].Id == $id and
         .[0].Config.Labels["devcorator.project-entry"] == $owner and
         .[0].Config.Labels["devcontainer.local_folder"] == $repo and
         .[0].Config.Labels["devcontainer.config_file"] == $config' > /dev/null || exit 1
      podman stop "$id" 9<&- > /dev/null || exit_code=1
      [[ $(podman inspect --format '{{.State.Status}}' "$id") == exited ]] || exit_code=1
      podman inspect --format '{{.Id}} {{.State.Status}}' "$id" >> "$run/development-final.txt" || exit_code=1
    done

    printf 'Retained fixture: %s\n' "$fixture"
  fi

  stat -Lc '%d:%i %a %u:%g %s %Y' "$DEV_COORDINATION_FILE" > "$run/coordination-after.txt" || exit_code=1
  cmp "$run/coordination-before.txt" "$run/coordination-after.txt" || exit_code=1
  printf 'Host development shutdown evidence: %s; exit=%s\n' "$run" "$exit_code"
  exit "$exit_code"
}

trap finish EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

# Preserve the declared socket's host-side source path for canonical sibling builds.
bash tests/publication/host/with-registry.sh env \
  "DEV_PODMAN_SOCKET=$DEV_PODMAN_SOCKET" bash tests/project-entry/exercise.sh "$@" \
  > "$run/verification.log" 2>&1
