#!/usr/bin/env bash
# Host-only orchestration. Select all, native, or client for independently runnable public seams.
set -euo pipefail

repo=$(realpath "$(dirname "${BASH_SOURCE[0]}")/../..")
cd "$repo"
# shellcheck source=.devcontainer/host/setup.sh
source .devcontainer/host/setup.sh
mode=${1:-all}
[[ "$mode" == all || "$mode" == native || "$mode" == client ]]
mkdir -p tests/output
run=$(mktemp -d "$repo/tests/output/registry.XXXXXX")
owner=${TEST_RUN_PREFIX:-devcorator}-$(basename "$run" | tr '[:upper:]' '[:lower:]')
outer=
image=localhost/devcorator-registry-fixture:$owner
server=$owner-server
volume=$owner-data
port=$((${TEST_REGISTRY_PORT:-15326} + 1))
provider=(--workspace-folder "$repo" --config "$repo/.devcontainer/devcontainer.json" --docker-path "$repo/.devcontainer/host/startup-podman.sh" --docker-compose-path /usr/bin/false)
labels=(--id-label "devcontainer.local_folder=$repo" --id-label "devcorator.registry-test=$owner")

finish() {
  local exit_code=$?
  trap - EXIT

  if podman container exists "$server"; then
    if [[ $(podman inspect --format '{{index .Config.Labels "devcorator.registry-fixture"}}' "$server") == "$owner" ]]; then
      podman rm -f "$server" >/dev/null || exit_code=1
    else
      exit_code=1
    fi
  fi

  if podman volume exists "$volume"; then
    if [[ $(podman volume inspect --format '{{index .Labels "devcorator.registry-fixture"}}' "$volume") == "$owner" ]]; then
      podman volume rm "$volume" >/dev/null || exit_code=1
    else
      exit_code=1
    fi
  fi

  if podman image exists "$image"; then
    if [[ $(podman image inspect --format '{{index .Labels "devcorator.registry-fixture"}}' "$image") == "$owner" ]]; then
      podman image rm --no-prune "$image" >/dev/null || exit_code=1
    else
      exit_code=1
    fi
  fi

  if [[ -z "$outer" ]]; then
    outer=$(podman ps -aq --filter "label=devcorator.registry-test=$owner")
  fi

  if [[ -n "$outer" ]]; then
    podman stop "$outer" >/dev/null || exit_code=1
    [[ $(podman inspect --format '{{.State.Status}}' "$outer") == exited ]] || exit_code=1
    printf 'Registry lab: %s stopped-retained (host verified)\n' "$outer"
  fi

  printf 'Registry output: %s; exit=%s\n' "$run" "$exit_code"
  exit "$exit_code"
}

trap finish EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

jq --arg name "$owner-development" '.runArgs += ["--name="+$name]' \
  .devcontainer/devcontainer.json > "$run/lab-config.json"
provider+=(--override-config "$run/lab-config.json")

printf 'Registry lab: workspace=%s config=.devcontainer/devcontainer.json initial=absent owner=%s\n' "$repo" "$owner"
export DEV_PODMAN_EVENTS_SINCE
DEV_PODMAN_EVENTS_SINCE=$(date -u +%FT%TZ)
timeout --signal=TERM --kill-after=10s 300s devcontainer up "${provider[@]}" "${labels[@]}" > "$run/up.json" 2> "$run/up.log"
outer=$(jq -er .containerId "$run/up.json")
printf 'Registry lab ID: %s\n' "$outer"
podman inspect "$outer" > "$run/lab-identity.json"
devcontainer exec "${provider[@]}" "${labels[@]}" go build -trimpath -o "$run/devcorator" ./cmd/devcorator
sha256sum "$run/devcorator"

if [[ "$mode" == all || "$mode" == native ]]; then
  bash tests/registry/native.sh "$run" "$owner" "$outer" | tee "$run/native.log"
fi

if [[ "$mode" == all || "$mode" == client ]]; then
  podman build --layers=true --memory=1g --jobs=1 --label "devcorator.registry-fixture=$owner" \
    --tag "$image" registry > "$run/application-build.log" 2>&1
  podman run --rm --network=none "$image" --version | tee "$run/server-version.log"
  podman volume create --label "devcorator.registry-fixture=$owner" "$volume" >/dev/null

  for phase in publish restart; do
    podman run -d --name "$server" --label "devcorator.registry-fixture=$owner" \
      --network "container:$outer" --user=65532:65532 --read-only --cap-drop=all \
      --security-opt=no-new-privileges --cpus=1 --memory=256m --pids-limit=128 \
      --env "REGISTRY_HTTP_ADDR=127.0.0.1:$port" \
      --mount "type=volume,src=$volume,dst=/var/lib/registry" "$image" > "$run/server-$phase.id"
    podman inspect "$server" | jq '.[0] | {Id,Image,Mounts,User:.Config.User,NetworkMode:.HostConfig.NetworkMode,PortBindings:.HostConfig.PortBindings}' | tee "$run/server-$phase.json"
    jq -e --arg outer "$outer" '.User == "65532:65532" and .NetworkMode == ("container:" + $outer) and ((.PortBindings // {}) | length) == 0' "$run/server-$phase.json" >/dev/null
    devcontainer exec "${provider[@]}" "${labels[@]}" bash tests/registry/client.sh "$run" "$port" "$phase" | tee "$run/client-$phase.log"
    podman stop "$server" >/dev/null
    podman logs "$server" > "$run/server-$phase.log" 2>&1
    podman rm "$server" >/dev/null
  done

  cmp "$run/manifest-publish.json" "$run/manifest-restart.json"
  cmp "$run/installed-publish.conf" "$run/installed-restart.conf"
  printf 'Independent application/client: immutable manifest and installed payload retained without republishing.\n'
fi
