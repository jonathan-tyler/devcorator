#!/usr/bin/env bash
set -euo pipefail

fixture=${1:?Expected sibling workspace}
export DEV_SMOKE_ID=${2:?Expected fixture identity}
export DEV_SMOKE_NAME=${3:?Expected sibling name}
export DEV_UID DEV_GID
DEV_UID=$(id -u)
DEV_GID=$(id -g)
provider=(--workspace-folder "$fixture" --docker-path dev-podman --docker-compose-path /usr/bin/false)
labels=(--id-label "devcontainer.local_folder=$fixture" --id-label "devcorator.smoke=$DEV_SMOKE_ID")

devcontainer up "${provider[@]}" "${labels[@]}" > "$fixture/up.json" 2> "$fixture/up.log"
devcontainer exec "${provider[@]}" "${labels[@]}" bash verify.sh "$DEV_SMOKE_ID" | tee "$fixture/exec.log"
test "$(< "$fixture/exec.log")" = sibling-command-ok
printf 'Sibling CLI result: %s marker=%s\n' "$(< "$fixture/up.json")" "$DEV_SMOKE_ID"
