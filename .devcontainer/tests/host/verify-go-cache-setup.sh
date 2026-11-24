#!/usr/bin/env bash
# Host-only: exercise first-use and conflicts without resetting persistent caches.
set -euo pipefail

repo=$(realpath "$(dirname "${BASH_SOURCE[0]}")/../../..")
cd "$repo"
# shellcheck source=.devcontainer/host/setup.sh
source .devcontainer/host/setup.sh
image=${TEST_CACHE_IMAGE:?Select a configured development image for the nonroot access probe}
engine=(podman --remote --url "$CONTAINER_HOST")
mkdir -p tests/output
run=$(mktemp -d "$repo/tests/output/${TEST_RUN_PREFIX:-devcorator}-cache-setup.XXXXXX")
owner=$(basename "$run")
modules=$owner-modules
build=$owner-build
probe=
creator=

for name in "$modules" "$build"; do
  if "${engine[@]}" volume exists "$name"; then
    printf 'Unexpected existing disposable volume: %s\n' "$name" >&2
    exit 1
  fi
done

finish() {
  local code=$?
  local name
  trap - EXIT

  if [[ -n "$creator" ]]; then
    wait "$creator" || code=1
  fi

  if [[ -n "$probe" ]]; then
    "${engine[@]}" rm -f "$probe" >/dev/null || code=1
  fi

  for name in "$modules" "$build"; do
    if "${engine[@]}" volume exists "$name"; then
      "${engine[@]}" volume rm "$name" >/dev/null || code=1
    fi
  done

  printf 'Setup verification output: %s\n' "$run"
  exit "$code"
}

trap finish EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

printf 'Disposable volume ownership: initial=absent modules=%s build=%s owner=%s\n' "$modules" "$build" "$owner"
"${engine[@]}" volume create --label "devcorator.cache-test=$owner" "$modules" > "$run/conflict-name.txt"
"${engine[@]}" volume inspect "$modules" > "$run/conflict-before.json"

if bash .devcontainer/host/go-caches.sh "$modules" "$build" > "$run/conflict-rejection.txt" 2>&1; then
  printf 'Unrecognized volume incorrectly adopted.\n' >&2
  exit 1
fi

grep -F 'Unrecognized/conflicting Go cache volume' "$run/conflict-rejection.txt"
"${engine[@]}" volume inspect "$modules" > "$run/conflict-after.json"
cmp "$run/conflict-before.json" "$run/conflict-after.json"

if "${engine[@]}" volume exists "$build"; then
  printf 'Conflict rejection incorrectly continued to create the build cache.\n' >&2
  exit 1
fi

# Only this explicitly created unused conflict fixture is removed, never a shared cache.
"${engine[@]}" volume rm "$modules" >/dev/null

printf 'Concurrent fresh setup start=%s\n' "$(date -u +%FT%T.%NZ)"
bash .devcontainer/host/go-caches.sh "$modules" "$build" > "$run/creator-a.txt" 2>&1 &
creator=$!
bash .devcontainer/host/go-caches.sh "$modules" "$build" > "$run/creator-b.txt" 2>&1
wait "$creator"
creator=
printf 'Concurrent fresh setup finish=%s\n' "$(date -u +%FT%T.%NZ)"
"${engine[@]}" volume inspect "$modules" "$build" > "$run/fresh-volumes.json"

for name in "$modules" "$build"; do
  root=$("${engine[@]}" volume inspect --format '{{.Mountpoint}}' "$name")
  [[ $(stat -c '%a %u:%g' "$root") == "700 $DEV_UID:$DEV_GID" ]]
  stat -c '%a %u:%g %n' "$root" >> "$run/roots.txt"
done

# This short-lived access probe uses the canonical image/user/socket/security policy.
# The command substitution in its command string runs inside the probe.
# shellcheck disable=SC2016
probe=$("${engine[@]}" create --name "$owner-access" --userns=keep-id --user nonroot \
  --security-opt=no-new-privileges --security-opt=label=disable --cpus=2 --memory=4g --pids-limit=512 \
  --env CONTAINER_HOST=unix:///run/podman/podman.sock \
  --env GOMODCACHE=/home/nonroot/go/pkg/mod --env GOCACHE=/home/nonroot/.cache/go-build \
  --mount "type=bind,source=$DEV_PODMAN_SOCKET,target=/run/podman/podman.sock,readonly" \
  --mount "type=bind,source=$repo,target=$repo,readonly" \
  --mount "type=volume,source=$modules,target=/home/nonroot/go/pkg/mod" \
  --mount "type=volume,source=$build,target=/home/nonroot/.cache/go-build" \
  --workdir "$repo" "$image" bash -c \
  'set -euo pipefail; dev-environment-check; id; go env GOMODCACHE GOCACHE; go build -o /tmp/cache-hello .devcontainer/tests/fixtures/go/main.go; test "$(/tmp/cache-hello)" = go-toolchain-ok')
printf 'Access probe ID=%s initial=created image=%s\n' "$probe" "$image"
"${engine[@]}" start --attach "$probe" > "$run/nonroot-access.txt" 2>&1
"${engine[@]}" inspect --format '{{.Id}} {{.State.Status}} exit={{.State.ExitCode}}' "$probe" > "$run/probe-final.txt"
[[ $("${engine[@]}" inspect --format '{{.State.ExitCode}}' "$probe") == 0 ]]
"${engine[@]}" rm "$probe" >/dev/null
probe=
bash .devcontainer/host/go-caches.sh "$modules" "$build" > "$run/populated-reuse.txt"
printf 'PASS: conflicting volume unchanged/refused; concurrent first use and actual nonroot Go access; populated reuse.\n'
