#!/usr/bin/env bash
# Physical-host orchestration: owns HTTPS and the development lab; children run inside the lab.
set -euo pipefail

repo=$(realpath "$(dirname "${BASH_SOURCE[0]}")/../../..")
cd "$repo"
# shellcheck source=.devcontainer/host/setup.sh
source .devcontainer/host/setup.sh
[[ $# -gt 0 ]] || { printf 'Usage: bash %s command [args...]\n' "$0" >&2; exit 2; }
coordination=${DEV_COORDINATION_FILE:-}

if [[ -n "$coordination" ]]; then
  [[ -f "$coordination" && ! -L "$coordination" && -r "$coordination" ]]
  coordination=$(realpath -e "$coordination")
  [[ "$coordination" != *','* && "$coordination" != *$'\n'* ]]
  exec 9< "$coordination"
  flock -w 60 -E 73 9
fi

mkdir -p tests/output
FEATURE_OUTPUT=$(mktemp -d "$repo/tests/output/${FEATURE_TEST_PREFIX:-}publication.XXXXXX")
suffix=$(basename "$FEATURE_OUTPUT")
FEATURE_OWNER=${suffix,,}

if [[ -z ${FEATURE_TEST_PREFIX:-} ]]; then
  FEATURE_OWNER=devcorator-publication-${suffix,,}
fi

FEATURE_NETWORK=$FEATURE_OWNER-network
FEATURE_LAB_REGISTRY=$FEATURE_OWNER-registry:5000
FEATURE_CA=$FEATURE_OUTPUT/tls/ca.crt
export FEATURE_OUTPUT FEATURE_OWNER FEATURE_NETWORK FEATURE_LAB_REGISTRY FEATURE_CA
registry=
network=
volume=
lab=
claims_verified=false
provider=(--workspace-folder "$repo" --config "$repo/.devcontainer/devcontainer.json" --docker-path "$repo/.devcontainer/host/startup-podman.sh" --docker-compose-path /usr/bin/false)
labels=(--id-label "devcontainer.local_folder=$repo" --id-label "devcorator.publication-lab=$FEATURE_OWNER")

# Source: Hummingbird Distribution 3.1.2 default, verified Linux/amd64 child manifest.
image=registry.access.redhat.com/hi/distribution@sha256:49122e4ad65b77fd4c62207a89268cc92651dbc1c011e58aeecf0628ba63c089

finish() {
  local exit_code=$?
  local project id tag ids
  trap - EXIT

  if [[ -n "$coordination" ]]; then
    if ! flock -w 60 -E 73 9; then
      printf 'Cleanup scheduling unavailable; returning 73 after exact owned-resource shutdown only.\n' >&2
      exit_code=73
    fi
  fi

  if [[ -z "$lab" && "$claims_verified" == true ]]; then
    lab=$(podman ps -aq --no-trunc --filter "label=devcorator.publication-lab=$FEATURE_OWNER")
  fi

  if [[ "$lab" == *$'\n'* ]]; then
    printf 'Ambiguous owned lab identity; refusing cleanup.\n' >&2
    exit 1
  fi

  if [[ -n "$lab" ]]; then
    if [[ ! "$lab" =~ ^[a-f0-9]{64}$ || $(podman inspect --format '{{.Id}} {{index .Config.Labels "devcorator.publication-lab"}}' "$lab") != "$lab $FEATURE_OWNER" ]]; then
      printf 'Refusing shutdown of an unverified development subject: %s\n' "$lab" >&2
      exit 1
    fi

    if ! podman stop "$lab" 9<&- >/dev/null || [[ $(podman inspect --format '{{.State.Status}}' "$lab") != exited ]]; then
      printf 'Owned lab shutdown unverified: %s; refusing cleanup that could race its processes.\n' "$lab" >&2
      exit 1
    fi

    podman inspect --format '{{.Id}} {{.State.Status}}' "$lab" > "$FEATURE_OUTPUT/lab-final.txt" || exit_code=1
    podman network disconnect "$FEATURE_NETWORK" "$lab" >/dev/null || exit_code=1
    printf 'Physical-host-verified development subject: %s stopped-retained; registry network detached\n' "$lab"
  fi

  # The stopped lab cannot race this backstop if host entry was interrupted before Go cleanup.
  for project in "$FEATURE_OUTPUT/target-project" "$FEATURE_OUTPUT/local-profile/target-project"; do
    ids=$(podman ps -aq --no-trunc --filter "label=devcontainer.local_folder=$project" \
      --filter "label=devcontainer.config_file=$project/.devcontainer/devcontainer.json") || exit_code=1

    for id in $ids; do
      podman rm -f "$id" >/dev/null || exit_code=1
      ! podman container exists "$id" || exit_code=1
      printf 'Host backstop removed exact owned target: %s\n' "$id"
    done
  done

  ids=$(podman ps -aq --no-trunc --filter "label=devcorator.test-consumer=$FEATURE_OWNER") || exit_code=1

  for id in $ids; do
    podman rm -f "$id" >/dev/null || exit_code=1
    ! podman container exists "$id" || exit_code=1
    printf 'Host backstop removed exact owned test consumer: %s\n' "$id"
  done

  if podman secret exists "$FEATURE_OWNER-auth"; then
    podman secret rm "$FEATURE_OWNER-auth" >/dev/null || exit_code=1
  fi

  rm -f "$FEATURE_OUTPUT/dummy-auth.json"

  for tag in "localhost/$FEATURE_OWNER-project:latest" "localhost/$FEATURE_OWNER-local-project:latest" \
    "localhost/$FEATURE_OWNER-old:latest" "localhost/$FEATURE_OWNER-new:latest" \
    "localhost/$FEATURE_OWNER-restarted:latest"; do
    if podman image exists "$tag"; then
      podman image untag "$tag" "$tag" || exit_code=1
    fi
  done

  if [[ -n "$registry" ]]; then
    if [[ $(podman inspect --format '{{.Id}} {{index .Config.Labels "devcorator.publication"}}' "$registry") == "$registry $FEATURE_OWNER" ]]; then
      podman logs "$registry" > "$FEATURE_OUTPUT/registry.log" 2>&1 || exit_code=1
      podman rm -f "$registry" >/dev/null && require_absent container "$registry" || exit_code=1
    else
      printf 'Refusing cleanup of an unverified registry: %s\n' "$registry" >&2
      exit_code=1
    fi
  fi

  if [[ -n "$volume" ]]; then
    if [[ $(podman volume inspect --format '{{index .Labels "devcorator.publication"}}' "$volume") == "$FEATURE_OWNER" ]]; then
      podman volume rm "$volume" >/dev/null && require_absent volume "$volume" || exit_code=1
    else
      printf 'Refusing cleanup of an unverified registry volume: %s\n' "$volume" >&2
      exit_code=1
    fi
  fi

  if [[ -n "$network" ]]; then
    podman network rm "$network" >/dev/null || exit_code=1
    ! podman network exists "$network" || exit_code=1
    printf 'Registry network: %s removed\n' "$network"
  fi

  rm -f "$FEATURE_OUTPUT/fixture-auth.json" "$FEATURE_OUTPUT/tls/ca.key" "$FEATURE_OUTPUT/tls/ca.crt" \
    "$FEATURE_OUTPUT/tls/server.key" "$FEATURE_OUTPUT/tls/server.crt" \
    "$FEATURE_OUTPUT/tls/server.csr" "$FEATURE_OUTPUT/tls/ca.srl" "$FEATURE_OUTPUT/tls/extensions"
  rmdir "$FEATURE_OUTPUT/tls" "$FEATURE_OUTPUT/docker" || exit_code=1
  printf 'Fixture output: %s; exit=%s\n' "$FEATURE_OUTPUT" "$exit_code"
  exit "$exit_code"
}

trap finish EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

mkdir "$FEATURE_OUTPUT/tls" "$FEATURE_OUTPUT/docker"
export DOCKER_CONFIG=$FEATURE_OUTPUT/docker REGISTRY_AUTH_FILE=$FEATURE_OUTPUT/fixture-auth.json
printf '{}\n' > "$REGISTRY_AUTH_FILE"
chmod 700 "$FEATURE_OUTPUT/tls"

require_absent() {
  local code=0
  podman "$1" exists "$2" || code=$?

  if [[ "$code" != 1 ]]; then
    printf 'Cannot claim %s %s (exists exit %s)\n' "$1" "$2" "$code" >&2
    return 1
  fi
}

require_absent container "$FEATURE_OWNER-registry"
require_absent container "$FEATURE_OWNER-lab"
require_absent network "$FEATURE_NETWORK"
require_absent volume "$FEATURE_OWNER-data"
[[ -z $(podman ps -aq --no-trunc --filter "label=devcorator.publication-lab=$FEATURE_OWNER") ]]
claims_verified=true

{
  date -u +%FT%TZ
  free -h
  df -h .
  podman info --format 'Engine: {{.Host.OS}}/{{.Host.Arch}} rootless={{.Host.Security.Rootless}}'
  printf 'Serial build decision: development lab <=4 GiB/2 CPUs; Feature builds <=2 GiB/jobs=1; registry <=256 MiB/1 CPU.\n'
  devcontainer --version
  podman version
} > "$FEATURE_OUTPUT/capacity-tools.txt"

openssl req -x509 -newkey rsa:2048 -nodes -days 1 -subj /CN=Disposable-Feature-CA \
  -keyout "$FEATURE_OUTPUT/tls/ca.key" -out "$FEATURE_CA" > "$FEATURE_OUTPUT/certificate.log" 2>&1
openssl req -newkey rsa:2048 -nodes -subj /CN=Disposable-Feature-Registry \
  -keyout "$FEATURE_OUTPUT/tls/server.key" -out "$FEATURE_OUTPUT/tls/server.csr" \
  >> "$FEATURE_OUTPUT/certificate.log" 2>&1
printf 'subjectAltName=IP:127.0.0.1,DNS:%s\nextendedKeyUsage=serverAuth\n' \
  "$FEATURE_OWNER-registry" > "$FEATURE_OUTPUT/tls/extensions"
openssl x509 -req -days 1 -in "$FEATURE_OUTPUT/tls/server.csr" \
  -CA "$FEATURE_CA" -CAkey "$FEATURE_OUTPUT/tls/ca.key" -CAcreateserial \
  -extfile "$FEATURE_OUTPUT/tls/extensions" -out "$FEATURE_OUTPUT/tls/server.crt" \
  >> "$FEATURE_OUTPUT/certificate.log" 2>&1
chmod 644 "$FEATURE_OUTPUT/tls/server.key"

podman pull "$image" > "$FEATURE_OUTPUT/pull.log" 2>&1
podman image inspect "$image" | jq '.[0] | {Id,RepoDigests,Architecture,Os,Config:{User:.Config.User,Entrypoint:.Config.Entrypoint}}' \
  > "$FEATURE_OUTPUT/registry-image.json"
jq -e '.Architecture == "amd64" and .Os == "linux"' "$FEATURE_OUTPUT/registry-image.json" >/dev/null

network=$(podman network create --label "devcorator.publication=$FEATURE_OWNER" "$FEATURE_NETWORK")
volume=$(podman volume create --label "devcorator.publication=$FEATURE_OWNER" "$FEATURE_OWNER-data")
registry=$(podman create --name "$FEATURE_OWNER-registry" --label "devcorator.publication=$FEATURE_OWNER" \
  --network "$FEATURE_NETWORK" --publish 127.0.0.1::5000 --cpus=1 --memory=256m --pids-limit=128 \
  --security-opt=no-new-privileges --volume "$volume:/var/lib/registry" \
  --mount "type=bind,source=$FEATURE_OUTPUT/tls/server.crt,target=/certs/server.crt,readonly" \
  --mount "type=bind,source=$FEATURE_OUTPUT/tls/server.key,target=/certs/server.key,readonly" \
  -e REGISTRY_HTTP_TLS_CERTIFICATE=/certs/server.crt -e REGISTRY_HTTP_TLS_KEY=/certs/server.key "$image")

podman start "$registry" >/dev/null
FEATURE_REGISTRY=127.0.0.1:$(podman port "$registry" 5000/tcp | cut -d: -f2)
export FEATURE_REGISTRY

ready=false

for attempt in {1..30}; do
  printf 'Readiness attempt %s\n' "$attempt"

  if curl --fail --silent --show-error --cacert "$FEATURE_CA" "https://$FEATURE_REGISTRY/v2/" \
    > "$FEATURE_OUTPUT/readiness.json" 2> "$FEATURE_OUTPUT/readiness.log"; then
    ready=true
    break
  fi

  sleep 1
done

[[ "$ready" == true ]] || { printf 'HTTPS registry not ready; inspect %s\n' "$FEATURE_OUTPUT/readiness.log" >&2; exit 1; }
jq -e '. == {}' "$FEATURE_OUTPUT/readiness.json" >/dev/null
printf 'Registry %s: physical-host=https://%s development-lab=https://%s trust=%s\n' \
  "$registry" "$FEATURE_REGISTRY" "$FEATURE_LAB_REGISTRY" "$FEATURE_CA"

# Node and curl trust are per process; no host trust or credential configuration is changed.
jq --arg network "$FEATURE_NETWORK" --arg name "$FEATURE_OWNER-lab" \
  '.runArgs += [("--network="+$network), ("--name="+$name)]' \
  .devcontainer/devcontainer.json > "$FEATURE_OUTPUT/lab-config.json"

if [[ -n "$coordination" ]]; then
  jq --arg file "$coordination" \
    '.mounts += ["source="+$file+",target=/run/dev-coordination.lock,type=bind,readonly"]' \
    "$FEATURE_OUTPUT/lab-config.json" > "$FEATURE_OUTPUT/coordinated-config.json"
  mv "$FEATURE_OUTPUT/coordinated-config.json" "$FEATURE_OUTPUT/lab-config.json"
fi

provider+=(--override-config "$FEATURE_OUTPUT/lab-config.json")
printf 'Development subject: workspace=%s canonical=.devcontainer/devcontainer.json override=%s initial=absent owner=%s\n' \
  "$repo" "$FEATURE_OUTPUT/lab-config.json" "$FEATURE_OWNER"

export DEV_PODMAN_EVENTS_SINCE
DEV_PODMAN_EVENTS_SINCE=$(date -u +%FT%TZ)
printf 'Startup events since: %s\n' "$DEV_PODMAN_EVENTS_SINCE"
timeout --signal=TERM --kill-after=10s 300s devcontainer up "${provider[@]}" "${labels[@]}" --log-level trace > "$FEATURE_OUTPUT/lab-up.json" 2> "$FEATURE_OUTPUT/lab-up.log" 9<&-
lab=$(jq -er .containerId "$FEATURE_OUTPUT/lab-up.json")
printf 'Development subject ID: %s\n' "$lab"
podman inspect "$lab" > "$FEATURE_OUTPUT/lab-identity.json"

# Ordinary lab commands enter through the configured CLI; engine calls above manage resources.
entry=(devcontainer exec "${provider[@]}" --container-id "$lab")

[[ $("${entry[@]}" pwd 9<&-) == "$repo" ]]
[[ $("${entry[@]}" id -u 9<&-) == "$DEV_UID" ]]
[[ $("${entry[@]}" id -g 9<&-) == "$DEV_GID" ]]
"${entry[@]}" dev-environment-check 9<&-

if [[ -n "$coordination" ]]; then
  [[ $("${entry[@]}" stat -Lc '%d:%i %a %u:%g %s' /run/dev-coordination.lock 9<&-) == "$(stat -Lc '%d:%i %a %u:%g %s' "$coordination")" ]]
  flock -u 9
fi

"${entry[@]}" env \
  -u NODE_TLS_REJECT_UNAUTHORIZED -u DEVCONTAINERS_OCI_AUTH \
  "FEATURE_REGISTRY=$FEATURE_LAB_REGISTRY" "FEATURE_CA=$FEATURE_CA" \
  "FEATURE_OUTPUT=$FEATURE_OUTPUT" "FEATURE_OWNER=$FEATURE_OWNER" \
  "FEATURE_SERVER_ID=$registry" "FEATURE_VOLUME=$volume" \
  "TEST_RUN_PREFIX=$FEATURE_OWNER" "AGENT_TEST_OWNER_PREFIX=$FEATURE_OWNER-" \
  "NATIVE_CHECK_BINARY=${NATIVE_CHECK_BINARY:-}" \
  "DOCKER_CONFIG=$FEATURE_OUTPUT/docker" "NODE_EXTRA_CA_CERTS=$FEATURE_CA" "$@" 9<&-
