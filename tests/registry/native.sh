#!/usr/bin/env bash
# Host-only public native process, delivered-context, ownership, and persistence checks.
set -euo pipefail

run=$1
owner=$2
outer=$3
binary=$run/devcorator
name=$owner-native
volume=$name-data
port=${TEST_REGISTRY_PORT:-15326}
base=$(podman inspect --format '{{.Image}}' "$outer")
image=localhost/devcorator-registry:$name
instances=("$name" "$owner-auto" "$owner-port" "$owner-container" "$owner-volume" "$owner-image")
sentinel=
unowned_volume=
unowned_image=
namespace_validated=false
mkdir -p "$run/tools"
ln -s "$(command -v podman)" "$run/tools/podman"

native() {
  PATH="$run/tools" "$binary" registry "$@"
}

refuse() {
  local meaning=$1
  shift
  local result

  if result=$(native "$@" 2>&1); then
    printf 'Unexpected success: %s\n' "$result" >&2
    return 1
  fi

  [[ "$result" == *"$meaning"* ]] || { printf 'Unexpected refusal: %s\n' "$result" >&2; return 1; }
  printf 'Expected refusal: %s\n' "$result"
}

finish() {
  local exit_code=$?
  trap - EXIT
  local instance id

  for instance in "${instances[@]}"; do
    if [[ "$namespace_validated" != true ]]; then
      break
    fi

    if podman container exists "$instance"; then
      id=$(podman inspect --format '{{.Id}}' "$instance")

      if [[ $(podman inspect --format '{{index .Config.Labels "io.devcorator.registry.owner"}}' "$id") == "$instance" ]]; then
        podman unpause "$id" >/dev/null 2>&1 || true
        podman rm -f "$id" >/dev/null || exit_code=1
      fi
    fi

    if podman volume exists "$instance-data"; then
      if [[ $(podman volume inspect --format '{{index .Labels "io.devcorator.registry.owner"}}' "$instance-data") == "$instance" ]]; then
        podman volume rm "$instance-data" >/dev/null || exit_code=1
      fi
    fi

    if podman image exists "localhost/devcorator-registry:$instance"; then
      if [[ $(podman image inspect --format '{{index .Labels "io.devcorator.registry.application"}}' "localhost/devcorator-registry:$instance") == distribution-3.1.2-v1 ]]; then
        podman image rm --no-prune "localhost/devcorator-registry:$instance" >/dev/null || exit_code=1
      fi
    fi
  done

  if [[ -n "$sentinel" ]]; then
    [[ $(podman inspect --format '{{.State.Status}}' "$sentinel") == created ]] || exit_code=1
    podman rm "$sentinel" >/dev/null || exit_code=1
  fi

  if [[ -n "$unowned_volume" ]]; then
    podman volume rm "$unowned_volume" >/dev/null || exit_code=1
  fi

  if [[ -n "$unowned_image" ]]; then
    podman image rm --no-prune "$unowned_image" >/dev/null || exit_code=1
  fi

  podman image exists "$base" || exit_code=1
  printf 'Native cleanup: only owned disposable instances removed; lab base preserved; exit=%s\n' "$exit_code"
  exit "$exit_code"
}

trap finish EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

for instance in "${instances[@]}"; do
  if podman container exists "$instance" || podman volume exists "$instance-data" || podman image exists "localhost/devcorator-registry:$instance"; then
    printf 'Disposable namespace collision: %s; refusing to reuse it.\n' "$instance" >&2
    exit 1
  fi
done

namespace_validated=true

# Inspect defaults only when absent: never start or replace an operational default instance.
if ! podman container exists devcorator-registry && ! podman volume exists devcorator-registry-data && ! podman image exists localhost/devcorator-registry:devcorator-registry; then
  native status | tee "$run/default-status.log"
  grep -F 'absent endpoint=http://localhost:5000 container=devcorator-registry ' "$run/default-status.log"
  grep -F 'volume=devcorator-registry-data' "$run/default-status.log"
fi

# Confine a copy in the existing lab; no additional socket exposure or source-readable process.
podman exec --workdir "$PWD" "$outer" go build -o "$run/sourcefree" ./tests/registry/sourcefree
podman exec --workdir "$PWD" "$outer" "$run/sourcefree" "$binary" "$PWD" \
  registry build --port "$port" --container-name "$name" --data-volume "$volume" | tee "$run/sourcefree.log"

# Seed a distinct, explicitly owned previous image. Native rebuild must change it without restart.
mkdir "$run/previous"
printf 'FROM %s\nLABEL devcorator.registry.previous="synthetic"\n' "$image" > "$run/previous/Containerfile"
podman build --layers=true --memory=1g --jobs=1 --tag "$image" "$run/previous" > "$run/previous-build.log" 2>&1
old_image=$(podman image inspect --format '{{.Id}}' "$image")
native status --port "$port" --container-name "$name" --data-volume "$volume" | tee "$run/native-absent.log"
grep -F 'absent endpoint=http://localhost:' "$run/native-absent.log"
native start --port "$port" --container-name "$name" --data-volume "$volume"
id=$(podman inspect --format '{{.Id}}' "$name")
started=$(podman inspect --format '{{.State.StartedAt}}' "$id")
native start --port "$port" --container-name "$name" --data-volume "$volume"
[[ $(podman inspect --format '{{.Id}} {{.State.StartedAt}}' "$name") == "$id $started" ]]
podman inspect "$name" | jq '.[0] | {Id,Image,Mounts,User:.Config.User,PortBindings:.HostConfig.PortBindings}' | tee "$run/native-before.json"
podman volume inspect "$volume" | tee "$run/native-volume.json"
native status --port "$port" --container-name "$name" --data-volume "$volume"
refuse 'configuration collision' start --port "$((port + 1))" --container-name "$name" --data-volume "$volume"

podman pause "$id" >/dev/null
refuse 'running-unready' status --port "$port" --container-name "$name" --data-volume "$volume"
podman unpause "$id" >/dev/null
mkdir -p "$run/native-features/dotfiles"
cp -R examples/features/dotfiles/. "$run/native-features/dotfiles/"
jq 'del(.installsAfter)' examples/features/dotfiles/devcontainer-feature.json > "$run/native-features/dotfiles/devcontainer-feature.json"
pin=components/overlayprofiles/internal/core/devcontainer-cli-version.txt
[[ $(devcontainer --version) == "$(<"$pin")" ]]
devcontainer features publish "$run/native-features" --registry "localhost:$port" --namespace synthetic
curl --noproxy '*' -fsS -H 'Accept: application/vnd.oci.image.manifest.v1+json' \
  "http://localhost:$port/v2/synthetic/dotfiles/manifests/1.0.0" > "$run/native-manifest-before.json"
sha256sum "$run/native-manifest-before.json"
native build --port "$port" --container-name "$name" --data-volume "$volume"
new_image=$(podman image inspect --format '{{.Id}}' "$image")
[[ "$new_image" != "$old_image" ]]
[[ $(podman inspect --format '{{.Id}} {{.Image}} {{.State.StartedAt}}' "$name") == "$id $old_image $started" ]]
refuse 'managed image mismatch' start --port "$port" --container-name "$name" --data-volume "$volume"
native stop --port "$port" --container-name "$name" --data-volume "$volume"
podman volume exists "$volume"
native status --port "$port" --container-name "$name" --data-volume "$volume" | tee "$run/native-stopped.log"
grep -F 'stopped endpoint=' "$run/native-stopped.log"
native start --port "$port" --container-name "$name" --data-volume "$volume"
new_id=$(podman inspect --format '{{.Id}}' "$name")
[[ "$new_id" != "$id" && $(podman inspect --format '{{.Image}}' "$name") == "$new_image" ]]
curl --noproxy '*' -fsS -H 'Accept: application/vnd.oci.image.manifest.v1+json' \
  "http://localhost:$port/v2/synthetic/dotfiles/manifests/1.0.0" > "$run/native-manifest-after.json"
cmp "$run/native-manifest-before.json" "$run/native-manifest-after.json"
podman inspect "$name" | jq '.[0] | {Id,Image,Mounts,User:.Config.User,PortBindings:.HostConfig.PortBindings}' | tee "$run/native-after.json"
printf 'Changed-image adoption: %s -> %s; container %s -> %s; published manifest retained.\n' "$old_image" "$new_image" "$id" "$new_id"

# Exercise automatic construction and a real port collision without touching operational defaults.
native start --port "$((port + 2))" --container-name "$owner-auto" --data-volume "$owner-auto-data"
native stop --port "$((port + 2))" --container-name "$owner-auto" --data-volume "$owner-auto-data"
refuse 'port' start --port "$port" --container-name "$owner-port" --data-volume "$owner-port-data"
sentinel=$(podman create --name "$owner-container" "$base")
refuse 'container/configuration collision' start --container-name "$owner-container" --data-volume "$owner-container-data"
[[ $(podman inspect --format '{{.State.Status}}' "$sentinel") == created ]]
unowned_volume=$(podman volume create "$owner-volume-data")
podman volume inspect "$unowned_volume" > "$run/unowned-volume-before.json"
refuse 'volume collision' start --container-name "$owner-volume" --data-volume "$unowned_volume"
podman volume inspect "$unowned_volume" > "$run/unowned-volume-after.json"
cmp "$run/unowned-volume-before.json" "$run/unowned-volume-after.json"
unowned_image=localhost/devcorator-registry:$owner-image
podman tag "$base" "$unowned_image"
refuse 'image collision' build --container-name "$owner-image" --data-volume "$owner-image-data"
[[ $(podman image inspect --format '{{.Id}}' "$unowned_image") == "$base" ]]
printf 'Safety: unrelated sentinel, unowned volume/image, and shared base identities preserved.\n'
native stop --port "$port" --container-name "$name" --data-volume "$volume"
