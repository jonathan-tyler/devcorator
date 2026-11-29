#!/usr/bin/env bash
# Development-lab-only: build/assert the distroless target sibling without development mounts.
set -euo pipefail

[[ -f /run/.containerenv && "$HOME" == /home/nonroot ]]

repo=$(realpath "$(dirname "${BASH_SOURCE[0]}")/..")
cd "$repo"
mkdir -p tests/output
run=$(mktemp -d "$repo/tests/output/${TEST_RUN_PREFIX:-devcorator}-runtime.XXXXXX")
owner=$(basename "$run")
image=localhost/devcorator-runtime:$owner

[[ $(podman info --format '{{.Host.Security.Rootless}} {{.Host.Arch}}') == 'true amd64' ]]
claimed=$(podman images -q --no-trunc --filter "reference=$image")
[[ -z "$claimed" ]]

finish() {
  local exit_code=$?
  trap - EXIT
  local id

  for id in $(podman ps -aq --filter "label=devcorator.runtime-test=$owner"); do
    podman rm -f "$id" >/dev/null || exit_code=1
  done

  if podman image exists "$image"; then
    podman image untag "$image" "$image" >/dev/null || exit_code=1
  fi

  local remaining

  remaining=$(podman images -q --no-trunc --filter "reference=$image") || exit_code=1
  [[ -z "$remaining" ]] || exit_code=1

  printf 'Runtime output: %s; owned containers/tag removed; exit=%s\n' "$run" "$exit_code"
  exit "$exit_code"
}

trap finish EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

podman build --no-cache --jobs=1 --memory=4g --target runtime --tag "$image" . > "$run/build.log" 2>&1
podman image inspect "$image" | jq '.[0] | {Id,Digest,Architecture,Os,User:.Config.User,Entrypoint:.Config.Entrypoint,Cmd:.Config.Cmd}' | tee "$run/image.json"
jq -e '.Architecture == "amd64" and .Os == "linux" and .User == "65532:65532"' "$run/image.json" >/dev/null

for option in bare -h --help forwarded-unavailable registry-help registry-status; do
  args=()
  expected=0

  if [[ "$option" != bare ]]; then
    args=("$option")
  fi

  if [[ "$option" == forwarded-unavailable ]]; then
    args=(read-configuration)
    expected=1
  fi

  if [[ "$option" == registry-help ]]; then
    args=(registry --help)
  elif [[ "$option" == registry-status ]]; then
    args=(registry status)
    expected=1
  fi

  id=$(podman create --name "$owner-$option" --label "devcorator.runtime-test=$owner" --network=none --read-only \
    --cap-drop=all --security-opt=no-new-privileges --cpus=1 --memory=128m "$image" "${args[@]}")
  [[ $(podman inspect "$id" | jq '.[0].Mounts | length') == 0 ]]
  podman start --attach "$id" > "$run/$option.log" 2>&1 || true
  observed=$(podman inspect --format '{{.State.ExitCode}}' "$id")
  [[ "$observed" == "$expected" ]]

  if [[ "$expected" == 0 ]]; then
    grep -F 'Usage:' "$run/$option.log"

    if [[ "$option" != registry-help ]]; then
      grep -F 'Registry management' "$run/$option.log"
      grep -F 'External execution tools are not bundled.' "$run/$option.log"
    fi
  elif [[ "$option" == registry-status ]]; then
    grep -F 'podman' "$run/$option.log"
    grep -F 'not found' "$run/$option.log"
  else
    grep -F 'Dev Container CLI admission: required @devcontainers/cli' "$run/$option.log"
    grep -F 'devcontainer' "$run/$option.log"
  fi

  printf 'Runtime %s: exit=%s container=%s no mounts/network\n' "$option" "$observed" "$id"
  podman rm "$id" >/dev/null
done

for executable in /bin/sh /bin/bash /usr/bin/dnf /usr/bin/ls /usr/local/bin/devcontainer /usr/bin/podman; do
  name=$(basename "$executable")

  if podman run --rm --name "$owner-absent-$name" --network=none --entrypoint "$executable" "$image" > "$run/absent-$name.log" 2>&1; then
    printf 'Unexpected runtime utility: %s\n' "$executable" >&2
    exit 1
  fi

  grep -E 'no such file|not found' "$run/absent-$name.log"
done
