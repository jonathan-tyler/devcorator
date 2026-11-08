#!/usr/bin/env bash
# Host-only fixture: owns HTTPS, isolated storage, readiness and scoped client trust.
set -euo pipefail

repo=$(realpath "$(dirname "${BASH_SOURCE[0]}")/../..")
cd "$repo"
# shellcheck source=.devcontainer/setup-host.sh
source .devcontainer/setup-host.sh
[[ $# -gt 0 ]] || { printf 'Usage: bash %s command [args...]\n' "$0" >&2; exit 2; }
mkdir -p tests/output
FEATURE_OUTPUT=$(mktemp -d "$repo/tests/output/${FEATURE_TEST_PREFIX:-}publication.XXXXXX")
suffix=$(basename "$FEATURE_OUTPUT")
FEATURE_OWNER=${suffix,,}

if [[ -z ${FEATURE_TEST_PREFIX:-} ]]; then
  FEATURE_OWNER=devcorator-publication-${suffix,,}
fi
FEATURE_NETWORK=$FEATURE_OWNER-network
FEATURE_OUTER_REGISTRY=$FEATURE_OWNER-registry:5000
FEATURE_CA=$FEATURE_OUTPUT/tls/ca.crt
export FEATURE_OUTPUT FEATURE_OWNER FEATURE_NETWORK FEATURE_OUTER_REGISTRY FEATURE_CA
registry=
network=
volume=

# Source: Hummingbird Distribution 3.1.2 default, verified Linux/amd64 child manifest.
image=registry.access.redhat.com/hi/distribution@sha256:49122e4ad65b77fd4c62207a89268cc92651dbc1c011e58aeecf0628ba63c089

finish() {
  local exit_code=$?
  trap - EXIT

  if [[ -n "$registry" ]]; then
    podman logs "$registry" > "$FEATURE_OUTPUT/registry.log" 2>&1 || exit_code=1
    podman rm -f "$registry" >/dev/null || exit_code=1
    ! podman container exists "$registry" || exit_code=1
    printf 'Disposable registry: %s removed\n' "$registry"
  fi

  if [[ -n "$volume" ]]; then
    podman volume rm "$volume" >/dev/null || exit_code=1
    ! podman volume exists "$volume" || exit_code=1
    printf 'Registry data volume: %s removed\n' "$volume"
  fi

  if [[ -n "$network" ]]; then
    podman network rm "$network" >/dev/null || exit_code=1
    ! podman network exists "$network" || exit_code=1
    printf 'Registry network: %s removed\n' "$network"
  fi

  rm -f "$FEATURE_OUTPUT/tls/ca.key" "$FEATURE_OUTPUT/tls/ca.crt" \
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
chmod 700 "$FEATURE_OUTPUT/tls"
{
  date -u +%FT%TZ
  free -h
  df -h .
  podman stats --no-stream
  printf 'Serial build decision: outer <=4 GiB/2 CPUs; Feature builds <=2 GiB/jobs=1; registry <=256 MiB/1 CPU.\n'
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
printf 'Registry %s: host=https://%s outer=https://%s trust=%s\n' \
  "$registry" "$FEATURE_REGISTRY" "$FEATURE_OUTER_REGISTRY" "$FEATURE_CA"
# Node and curl trust are per process; no host trust or credential configuration is changed.
env -u NODE_TLS_REJECT_UNAUTHORIZED -u DEVCONTAINERS_OCI_AUTH \
  DOCKER_CONFIG="$FEATURE_OUTPUT/docker" NODE_EXTRA_CA_CERTS="$FEATURE_CA" "$@"
