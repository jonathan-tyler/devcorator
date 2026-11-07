#!/usr/bin/env bash
set -euo pipefail

repo=$(realpath "$(dirname "${BASH_SOURCE[0]}")/..")
cd "$repo"
mkdir -p tests/output
run=$(mktemp -d "$repo/tests/output/smoke.XXXXXX")
run_id=devcorator-$(basename "$run")
export CONTAINER_HOST=unix://${DEV_PODMAN_SOCKET:-${XDG_RUNTIME_DIR:-/run/user/$(id -u)}/podman/podman.sock}
unset CONTAINER_CONNECTION DOCKER_HOST
engine=(podman --remote --url "$CONTAINER_HOST")
labels=(--id-label "devcontainer.local_folder=$repo" --id-label "devcorator.smoke=$run_id-outer")
outer=
sentinel=
base_image=
child_name=$run_id-child
child_image=

cleanup_fixtures() {
  local cleanup_failed=0

  if "${engine[@]}" container exists "$child_name"; then
    if [[ $("${engine[@]}" inspect --format '{{index .Config.Labels "devcorator.smoke"}}' "$child_name") != "$run_id" ]]; then
      printf 'Refusing container cleanup: fixture ownership mismatch.\n' >&2
      return 1
    fi

    child_image=$("${engine[@]}" inspect --format '{{.Image}}' "$child_name")
    "${engine[@]}" rm -f "$child_name" || cleanup_failed=1
  fi

  # A successful build can precede a failed start; find only this run's final fixture image.
  if [[ -z "$child_image" ]]; then
    child_image=$("${engine[@]}" images -q --no-trunc --filter "label=devcorator.fixture=$run_id" --filter dangling=false)
  fi

  if [[ -n "$child_image" && "$child_image" != "$base_image" ]]; then
    if [[ $("${engine[@]}" image inspect --format '{{index .Labels "devcorator.fixture"}}' "$child_image") == "$run_id" ]]; then
      "${engine[@]}" image rm --no-prune "$child_image" || cleanup_failed=1
    else
      printf 'Refusing image cleanup: fixture ownership mismatch.\n' >&2
      cleanup_failed=1
    fi
  fi

  child_image=

  return "$cleanup_failed"
}

finish() {
  local exit_code=$?
  trap - EXIT
  cleanup_fixtures || exit_code=1

  # Recover an owned outer container even if the CLI failed before returning its ID.
  if [[ -z "$outer" ]]; then
    outer=$("${engine[@]}" ps -aq --filter "label=devcorator.smoke=$run_id-outer")
  fi

  if [[ -n "$outer" ]]; then
    "${engine[@]}" stop "$outer" >/dev/null || exit_code=1
    if [[ $("${engine[@]}" inspect --format '{{.State.Status}}' "$outer") != exited ]]; then
      printf 'Outer container did not stop: %s\n' "$outer" >&2
      exit_code=1
    fi

    printf 'Outer disposition: %s exited (retained).\n' "$outer"
  fi

  if [[ -n "$sentinel" ]]; then
    "${engine[@]}" rm "$sentinel" >/dev/null || exit_code=1
  fi

  printf 'Smoke artifacts: %s\n' "$run"
  exit "$exit_code"
}

trap finish EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

printf 'Outer subject: workspace=%s config=.devcontainer/devcontainer.json initial=absent owner=%s final=stopped-retained\n' "$repo" "$run_id"
development/devcontainer.sh up --build-no-cache "${labels[@]}" > "$run/outer-up.json" 2> "$run/outer-up.log"
outer=$(jq -er '.containerId' "$run/outer-up.json")
printf 'Outer ID: %s\n' "$outer"
test "$("${engine[@]}" inspect --format '{{index .Config.Labels "devcorator.smoke"}}' "$outer")" = "$run_id-outer"
test "$("${engine[@]}" exec "$outer" id -u)" = "$(id -u)"
test "$("${engine[@]}" exec "$outer" id -g)" = "$(id -g)"
"${engine[@]}" exec "$outer" stat -c 'Socket: %F %a %u:%g %n' /run/podman/podman.sock
"${engine[@]}" inspect "$outer" | jq '.[0] | {Id,Image,Mounts,User:.Config.User}' > "$run/outer-identity.json"

mkdir -p "$run/go"
cp tests/fixtures/go/main.go "$run/go/main.go"
development/devcontainer.sh exec "${labels[@]}" bash tests/verify-toolchain.sh "$run/go" | tee "$run/toolchain.log"

base_image=$("${engine[@]}" inspect --format '{{.Image}}' "$outer")
sentinel=$("${engine[@]}" create --label "devcorator.sentinel=$run_id" "$base_image" sleep infinity)
printf 'Sentinel ID: %s\n' "$sentinel"

mkdir -p "$run/sibling/.devcontainer"
cp tests/fixtures/sibling/Containerfile tests/fixtures/sibling/devcontainer.json "$run/sibling/.devcontainer/"
cp tests/fixtures/sibling/verify.sh "$run/sibling/verify.sh"
printf '%s\n' "$run_id" > "$run/sibling/workspace-marker"
printf 'Sibling subject: workspace=%s initial=absent owner=%s final=removed\n' "$run/sibling" "$run_id"
development/devcontainer.sh exec "${labels[@]}" bash tests/sibling-smoke.sh "$run/sibling" "$run_id" "$child_name"
child=$(jq -er '.containerId' "$run/sibling/up.json")
test "$("${engine[@]}" inspect --format '{{.Id}}' "$child_name")" = "$child"
test "$("${engine[@]}" inspect --format '{{index .Config.Labels "devcorator.smoke"}}' "$child")" = "$run_id"
test "$("${engine[@]}" inspect --format '{{range .Mounts}}{{.Source}}|{{.Destination}}{{end}}' "$child")" = "$run/sibling|$run/sibling"
"${engine[@]}" inspect "$child" | jq '.[0] | {Id,Image,Mounts,Labels:.Config.Labels}' > "$run/sibling-identity.json"
printf 'SOCKET: sibling ID=%s matches host; marker=%s; command=sibling-command-ok\n' "$child" "$run_id"

before=$(stat -c '%a %u:%g' "${CONTAINER_HOST#unix://}")

if development/devcontainer.sh exec "${labels[@]}" env CONTAINER_HOST=unix:///run/podman/absent.sock dev-environment-check > "$run/missing-socket.log" 2>&1; then
  printf 'Missing socket incorrectly reported ready.\n' >&2
  exit 1
fi

grep -F 'Podman socket unavailable:' "$run/missing-socket.log"
grep -F 'do not broaden permissions' "$run/missing-socket.log" >/dev/null

if "${engine[@]}" exec --user 65534:65534 "$outer" dev-podman info > "$run/inaccessible-socket.log" 2>&1; then
  printf 'Inaccessible socket incorrectly reported success.\n' >&2
  exit 1
fi

grep -F 'Podman socket unavailable:' "$run/inaccessible-socket.log"
test "$(stat -c '%a %u:%g' "${CONTAINER_HOST#unix://}")" = "$before"
printf 'FAILURE: missing/inaccessible sockets rejected; socket ownership/mode unchanged (%s).\n' "$before"

cleanup_fixtures

if "${engine[@]}" container exists "$child_name"; then
  printf 'Sibling survived fixture cleanup.\n' >&2
  exit 1
fi

test "$("${engine[@]}" inspect --format '{{.State.Status}}' "$sentinel")" = created
"${engine[@]}" image exists "$base_image"
printf 'CLEANUP: sibling absent; sentinel %s intact (created); shared images/caches retained.\n' "$sentinel"
