#!/usr/bin/env bash
# Host-only: Go and container-scoped checks run through the selected Dev Container.
set -euo pipefail

repo=$(realpath "$(dirname "${BASH_SOURCE[0]}")/..")
cd "$repo"
# shellcheck source=.devcontainer/setup-host.sh
source .devcontainer/setup-host.sh
shellcheck .devcontainer/*.sh tests/*.sh tests/features/*.sh tests/features/fixture/*.sh tests/registry/*.sh examples/features/*/install.sh
shellcheck tests/startup/*.sh tests/startup/fixtures/podman
bash tests/startup/arguments.sh

for script in tests/*.sh tests/features/*.sh tests/features/fixture/*.sh tests/registry/*.sh examples/features/*/install.sh; do
  bash -n "$script"
done

for config in examples/features/*/devcontainer-feature.json tests/features/fixture/devcontainer.json; do
  jq -e . "$config" >/dev/null
done

git diff --check
mkdir -p tests/output
run=$(mktemp -d "$repo/tests/output/application.XXXXXX")
owner=${TEST_RESOURCE_PREFIX:-devcorator-}$(basename "$run")
outer=
provider=(--workspace-folder "$repo" --docker-path "$repo/.devcontainer/host-podman.sh" --docker-compose-path /usr/bin/false)
labels=(--id-label "devcontainer.local_folder=$repo" --id-label "devcorator.application-test=$owner")

finish() {
  local exit_code=$?
  trap - EXIT

  if [[ -z "$outer" ]]; then
    outer=$(podman ps -aq --filter "label=devcorator.application-test=$owner")
  fi

  if [[ -n "$outer" ]]; then
    podman stop "$outer" >/dev/null || exit_code=1
    [[ $(podman inspect --format '{{.State.Status}}' "$outer") == exited ]] || exit_code=1
    printf 'Development subject: %s stopped-retained\n' "$outer"
  fi

  printf 'Application output: %s; exit=%s\n' "$run" "$exit_code"
  exit "$exit_code"
}

trap finish EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
printf 'Development subject: workspace=%s config=.devcontainer/devcontainer.json initial=absent owner=%s\n' "$repo" "$owner"
devcontainer up "${provider[@]}" "${labels[@]}" > "$run/up.json" 2> "$run/up.log"
outer=$(jq -er .containerId "$run/up.json")
printf 'Development subject ID: %s\n' "$outer"
devcontainer exec "${provider[@]}" "${labels[@]}" bash tests/container-checks.sh | tee "$run/go-checks.log"
bash tests/runtime-verify.sh | tee "$run/runtime.log"
bash tests/features/verify.sh | tee "$run/features.log"
