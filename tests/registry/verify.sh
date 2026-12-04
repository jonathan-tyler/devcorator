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
server_id=
client_cli_dir=

if [[ -n ${DEV_TEST_CLI_PREFIX:-} ]]; then
  client_cli_dir=$(realpath -e "$DEV_TEST_CLI_PREFIX/node_modules/.bin")
  [[ "$mode" == client && "$client_cli_dir" == "$repo/tests/output/"* && -x "$client_cli_dir/devcontainer" && -n ${DEV_TEST_CLI_VERSION:-} ]]
fi

provider=(--workspace-folder "$repo" --config "$repo/.devcontainer/devcontainer.json" --docker-path "$repo/.devcontainer/host/startup-podman.sh" --docker-compose-path /usr/bin/false)
labels=(--id-label "devcontainer.local_folder=$repo" --id-label "devcorator.registry-test=$owner")

require_absent() {
  local code=0
  podman "$1" exists "$2" || code=$?
  [[ "$code" == 1 ]] || { printf 'Cannot claim %s %s (exists exit %s)\n' "$1" "$2" "$code" >&2; return 1; }
}

require_absent container "$server"
require_absent container "$owner-development"
require_absent volume "$volume"
require_absent image "$image"
[[ -z $(podman ps -aq --no-trunc --filter "label=devcorator.registry-test=$owner") ]]

finish() {
  local exit_code=$?
  local found
  trap - EXIT

  if podman container exists "$server"; then
    found=$(podman inspect --format '{{.Id}} {{index .Config.Labels "devcorator.registry-fixture"}}' "$server")

    if [[ "$server_id" =~ ^[a-f0-9]{64}$ && "$found" == "$server_id $owner" ]]; then
      podman rm -f "$server_id" >/dev/null || exit_code=1
    else
      exit_code=1
    fi
  fi

  require_absent container "$server" || exit_code=1

  if podman volume exists "$volume"; then
    if [[ $(podman volume inspect --format '{{index .Labels "devcorator.registry-fixture"}}' "$volume") == "$owner" ]]; then
      podman volume rm "$volume" >/dev/null || exit_code=1
    else
      exit_code=1
    fi
  fi

  require_absent volume "$volume" || exit_code=1

  if podman image exists "$image"; then
    if [[ $(podman image inspect --format '{{index .Labels "devcorator.registry-fixture"}}' "$image") == "$owner" ]]; then
      podman image rm --no-prune "$image" >/dev/null || exit_code=1
    else
      exit_code=1
    fi
  fi

  require_absent image "$image" || exit_code=1

  if [[ -z "$outer" ]]; then
    outer=$(podman ps -aq --no-trunc --filter "label=devcorator.registry-test=$owner" --filter "label=devcontainer.local_folder=$repo")
  fi

  if [[ -n "$outer" ]]; then
    if [[ ! "$outer" =~ ^[a-f0-9]{64}$ || $(podman inspect --format '{{.Id}} {{index .Config.Labels "devcorator.registry-test"}}' "$outer") != "$outer $owner" ]]; then
      printf 'Refusing shutdown of unexpected development lab: %s\n' "$outer" >&2
      exit 1
    fi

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

mkdir "$run/host-docker"
export DOCKER_CONFIG=$run/host-docker REGISTRY_AUTH_FILE=$run/engine-auth.json
printf '{}\n' > "$REGISTRY_AUTH_FILE"

printf 'Registry lab: workspace=%s config=.devcontainer/devcontainer.json initial=absent owner=%s\n' "$repo" "$owner"
export DEV_PODMAN_EVENTS_SINCE
DEV_PODMAN_EVENTS_SINCE=$(date -u +%FT%TZ)
timeout --signal=TERM --kill-after=10s 300s devcontainer up "${provider[@]}" "${labels[@]}" > "$run/up.json" 2> "$run/up.log"
outer=$(jq -er '.containerId | select(test("^[a-f0-9]{64}$"))' "$run/up.json")
printf 'Registry lab ID: %s\n' "$outer"
podman inspect "$outer" > "$run/lab-identity.json"
entry=(devcontainer exec "${provider[@]}" --container-id "$outer")
[[ $("${entry[@]}" pwd) == "$repo" && $("${entry[@]}" id -u) == "$DEV_UID" && $("${entry[@]}" id -g) == "$DEV_GID" ]]
"${entry[@]}" dev-environment-check

if [[ "$mode" == all || "$mode" == native ]]; then
  "${entry[@]}" go build -trimpath -o "$run/devcorator" ./cmd/devcorator
  sha256sum "$run/devcorator"
  bash tests/registry/native.sh "$run" "$owner" "$outer" | tee "$run/native.log"
fi

if [[ "$mode" == all || "$mode" == client ]]; then
  "${entry[@]}" env "REGISTRY_AUTH_FILE=$REGISTRY_AUTH_FILE" podman build --layers=true --memory=1g --jobs=1 --label "devcorator.registry-fixture=$owner" \
    --tag "$image" registry > "$run/application-build.log" 2>&1
  require_absent container "$server-version"
  podman run --rm --name "$server-version" --label "devcorator.registry-fixture=$owner" --network=none "$image" --version | tee "$run/server-version.log"
  require_absent container "$server-version"
  podman volume create --label "devcorator.registry-fixture=$owner" "$volume" >/dev/null

  # Allocate within the lab's network namespace; nothing is published on the host.
  port=$("${entry[@]}" node tests/registry/allocate-port.mjs)
  [[ "$port" =~ ^[0-9]+$ ]]
  revision=$(git rev-parse HEAD)
  printf 'Standalone Feature fixture: revision=%s lab=%s owner=%s endpoint=127.0.0.1:%s\n' "$revision" "$outer" "$owner" "$port"

  for phase in publish restart; do
    require_absent container "$server"
    podman volume inspect "$volume" | jq '.[0] | {Name,Driver,Scope,Mountpoint,CreatedAt,Labels}' > "$run/volume-$phase.json"
    jq -e --arg owner "$owner" --arg volume "$volume" '.Name == $volume and .Driver == "local" and .Scope == "local" and .Labels["devcorator.registry-fixture"] == $owner' \
      "$run/volume-$phase.json" >/dev/null

    server_id=$(podman create --name "$server" --label "devcorator.registry-fixture=$owner" \
      --network "container:$outer" --user=65532:65532 --read-only --cap-drop=all \
      --security-opt=no-new-privileges --cpus=1 --memory=256m --pids-limit=128 \
      --env "REGISTRY_HTTP_ADDR=127.0.0.1:$port" \
      --mount "type=volume,src=$volume,dst=/var/lib/registry" "$image")
    [[ "$server_id" =~ ^[a-f0-9]{64}$ ]]
    printf '%s\n' "$server_id" > "$run/server-$phase.id"
    podman start "$server_id" >/dev/null
    podman inspect "$server_id" | jq '.[0] | {Id,Image,Mounts,User:.Config.User,NetworkMode:.HostConfig.NetworkMode,PortBindings:.HostConfig.PortBindings}' | tee "$run/server-$phase.json"
    jq -e --arg outer "$outer" --arg volume "$volume" \
      '.User == "65532:65532" and .NetworkMode == ("container:" + $outer) and ((.PortBindings // {}) | length) == 0 and
       any(.Mounts[]; .Name == $volume and .Destination == "/var/lib/registry" and .RW)' "$run/server-$phase.json" >/dev/null
    "${entry[@]}" env "DEV_TEST_CLI_VERSION=${DEV_TEST_CLI_VERSION:-}" "DEV_TEST_ISOLATE_FEATURE_TAG=${DEV_TEST_ISOLATE_FEATURE_TAG:-0}" \
      "DEV_TEST_CLI_DIR=$client_cli_dir" bash tests/registry/client.sh "$run" "$port" "$phase" | tee "$run/client-$phase.log"
    [[ $(podman inspect --format '{{.Id}} {{index .Config.Labels "devcorator.registry-fixture"}}' "$server") == "$server_id $owner" ]]
    podman stop "$server_id" >/dev/null
    podman logs "$server_id" > "$run/server-$phase.log" 2>&1
    podman rm "$server_id" >/dev/null
    require_absent container "$server_id"
  done

  [[ $(<"$run/server-publish.id") != "$(<"$run/server-restart.id")" ]]
  cmp "$run/volume-publish.json" "$run/volume-restart.json"
  cmp "$run/manifest-publish.json" "$run/manifest-restart.json"
  cmp "$run/installed-publish.conf" "$run/installed-restart.conf"
  cmp "$run/installed-vimrc-publish.sha" "$run/installed-vimrc-restart.sha"
  printf 'Independent application/client: immutable manifest and installed payload retained without republishing.\n'
fi
