#!/usr/bin/env bash
# Host-only: callers serialize this campaign with their existing scheduling lock.
set -euo pipefail

repo=$(realpath "$(dirname "${BASH_SOURCE[0]}")/../../..")
cd "$repo"
# shellcheck source=.devcontainer/host/setup.sh
source .devcontainer/host/setup.sh
mkdir -p tests/output
run=$(mktemp -d "$repo/tests/output/${TEST_RUN_PREFIX:-devcorator}-go-caches.XXXXXX")
owner=$(basename "$run")
engine=(podman --remote --url "$CONTAINER_HOST")
labs=()
pids=()
sentinel=
probes=()

finish() {
  local code=$?
  local id
  trap - EXIT

  for id in "${probes[@]}"; do
    if "${engine[@]}" container exists "$id"; then
      "${engine[@]}" rm -f "$id" >/dev/null || code=1
    fi
  done

  for id in "${pids[@]}"; do
    wait "$id" || code=1
  done

  # Unique labels recover only this campaign's subjects after partial CLI startup.
  while read -r id; do
    [[ -n "$id" ]] || continue
    "${engine[@]}" stop --time 10 "$id" >/dev/null || code=1
    "${engine[@]}" inspect --format '{{.Id}} {{.State.Status}}' "$id" >> "$run/final-subjects.txt" || code=1
    [[ $("${engine[@]}" inspect --format '{{.State.Status}}' "$id") == exited ]] || code=1
  done < <("${engine[@]}" ps -aq --no-trunc --filter "label=devcorator.cache-test=$owner")

  "${engine[@]}" volume inspect devcorator-go-modules devcorator-go-build-v1 > "$run/volumes-final.json" || code=1

  if [[ -n "$sentinel" ]]; then
    [[ $("${engine[@]}" inspect --format '{{.Id}} {{.State.Status}}' "$sentinel") == "$sentinel created" ]] || code=1
    printf '%s unchanged-created\n' "$sentinel" > "$run/sentinel-final.txt"
    "${engine[@]}" rm "$sentinel" >/dev/null || code=1
  fi

  printf 'Cache verification output: %s\n' "$run"
  exit "$code"
}

trap finish EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

"${engine[@]}" volume inspect devcorator-go-modules devcorator-go-build-v1 > "$run/volumes-before.json"
socket_before=$(stat -c '%a %u:%g' "$DEV_PODMAN_SOCKET")

for name in devcorator-go-modules devcorator-go-build-v1; do
  root=$("${engine[@]}" volume inspect --format '{{.Mountpoint}}' "$name")
  stat -c '%a %u:%g %n' "$root" >> "$run/root-access-before.txt"
done

module=example.com/cache-probe/$(basename "$run" | tr '[:upper:].' '[:lower:]-')

for slot in a b; do
  workspace=$run/$slot
  mkdir -p "$workspace"
  cp .devcontainer/tests/fixtures/cache-proxy/main.go "$workspace/proxy-generator.go"
  cp .devcontainer/tests/cache-consumer.sh "$workspace/consumer.sh"
  jq --arg name "$owner-$slot" '.runArgs += ["--name="+$name]' \
    .devcontainer/devcontainer.json > "$run/$slot-config.json"
  provider=(--workspace-folder "$workspace" --config "$repo/.devcontainer/devcontainer.json"
    --override-config "$run/$slot-config.json" --docker-path "$repo/.devcontainer/host/startup-podman.sh"
    --docker-compose-path /usr/bin/false)

  printf 'Subject workspace=%s config=%s initial=absent owner=%s\n' "$workspace" "$run/$slot-config.json" "$owner"
  DEV_PODMAN_EVENTS_SINCE=$(date -u +%FT%TZ) devcontainer up "${provider[@]}" \
    --id-label "devcontainer.local_folder=$workspace" --id-label "devcorator.cache-test=$owner" \
    > "$run/$slot-up.json" 2> "$run/$slot-up.log"
  id=$(jq -er '.containerId' "$run/$slot-up.json")
  labs+=("$id")
  printf 'Subject %s=%s\n' "$slot" "$id"
  "${engine[@]}" inspect "$id" > "$run/$slot-inspect.json"
  jq -e --arg workspace "$workspace" --arg socket "$DEV_PODMAN_SOCKET" \
    '.[0] | (.Mounts | length) == 4 and
     any(.Mounts[]; .Source == $workspace and .Destination == $workspace and .RW) and
     any(.Mounts[]; .Source == $socket and .Destination == "/run/podman/podman.sock" and .RW == false) and
     any(.Mounts[]; .Name == "devcorator-go-modules" and .Destination == "/home/nonroot/go/pkg/mod" and .RW) and
     any(.Mounts[]; .Name == "devcorator-go-build-v1" and .Destination == "/home/nonroot/.cache/go-build" and .RW)' \
    "$run/$slot-inspect.json" >/dev/null
  devcontainer exec "${provider[@]}" --container-id "$id" \
    bash -c 'set -e; id; go env GOMODCACHE GOCACHE GOPATH GOBIN; command -v gopls; gopls version; dev-environment-check' \
    > "$run/$slot-layout.txt"
  devcontainer exec "${provider[@]}" --container-id "$id" \
    go run proxy-generator.go "$workspace" "$module"
  rm "$workspace/proxy-generator.go"
  printf 'module cache-consumer\n\ngo 1.27\n\nrequire %s v1.0.0\n' "$module" > "$workspace/go.mod"
  printf 'package main\nimport ("fmt"; value "%s")\nfunc main() { fmt.Println(value.Value()) }\n' "$module" > "$workspace/main.go"
  cp .devcontainer/tests/fixtures/cache-test.txt "$workspace/main_test.go"
done

[[ ${labs[0]} != "${labs[1]}" ]]
image=$("${engine[@]}" inspect --format '{{.Image}}' "${labs[0]}")
sentinel=$("${engine[@]}" create --name "$owner-sentinel" --label "devcorator.sentinel=$owner" "$image" true)
printf '%s created owner=%s\n' "$sentinel" "$owner" > "$run/sentinel-before.txt"

# A home file and installed-bin file in A must not appear in B.
# These variables belong to each container, not the host.
# shellcheck disable=SC2016
"${engine[@]}" exec "${labs[0]}" bash -c 'set -e; mkdir -p "$GOPATH/bin"; printf private > "$HOME/private-probe"; printf private > "$GOPATH/bin/private-probe"'
# shellcheck disable=SC2016
"${engine[@]}" exec "${labs[1]}" bash -c 'set -e; test ! -e "$HOME/private-probe"; test ! -e "$GOPATH/bin/private-probe"'

for slot in a b; do
  index=0
  [[ "$slot" == a ]] || index=1
  devcontainer exec --workspace-folder "$run/$slot" --container-id "${labs[$index]}" \
    --config "$repo/.devcontainer/devcontainer.json" --override-config "$run/$slot-config.json" \
    --docker-path "$repo/.devcontainer/host/startup-podman.sh" --docker-compose-path /usr/bin/false \
    env CACHE_TEST_MODULE="$module" bash consumer.sh > "$run/$slot-operations.log" 2>&1 &
  pids+=("$!")
done

for _ in {1..120}; do
  [[ ! -f "$run/a/test-active" || ! -f "$run/b/test-active" ]] || break

  for pid in "${pids[@]}"; do
    kill -0 "$pid" || { printf 'A consumer exited before overlap; inspect operation logs.\n' >&2; exit 1; }
  done

  sleep 1
done

[[ -f "$run/a/test-active" && -f "$run/b/test-active" ]]
date -u +%FT%T.%NZ > "$run/overlap-observed.txt"
"${engine[@]}" top "${labs[0]}" pid args > "$run/a-active-processes.txt"
"${engine[@]}" top "${labs[1]}" pid args > "$run/b-active-processes.txt"
# Concurrent setup reuse must not disturb either active consumer.
bash .devcontainer/host/go-caches.sh > "$run/active-reuse-a.txt" &
reuse_pid=$!
bash .devcontainer/host/go-caches.sh > "$run/active-reuse-b.txt"
wait "$reuse_pid"
touch "$run/a/release-test" "$run/b/release-test"

for pid in "${pids[@]}"; do
  wait "$pid"
done

pids=()
# Reusing setup must not modify populated cache roots or their ownership/modes.
bash .devcontainer/host/go-caches.sh > "$run/reuse-setup.txt"
"${engine[@]}" volume inspect devcorator-go-modules devcorator-go-build-v1 > "$run/volumes-populated.json"

# Invalid settings cannot silently fall back to a private cache.
if "${engine[@]}" exec --env GOCACHE=/tmp/private-cache "${labs[0]}" dev-environment-check > "$run/invalid-access.txt" 2>&1; then
  printf 'Invalid Go cache settings incorrectly accepted.\n' >&2
  exit 1
fi

grep -F 'Go cache unavailable: GOCACHE' "$run/invalid-access.txt"

# Missing and read-only mounts test real failures without changing an active volume.
for mode in missing readonly; do
  mounts=()

  if [[ "$mode" == readonly ]]; then
    mounts=(--mount 'type=volume,source=devcorator-go-modules,target=/home/nonroot/go/pkg/mod,readonly'
      --mount 'type=volume,source=devcorator-go-build-v1,target=/home/nonroot/.cache/go-build,readonly')
  fi

  probe=$("${engine[@]}" create --name "$owner-$mode" --userns=keep-id \
    --security-opt=no-new-privileges --security-opt=label=disable --cpus=2 --memory=4g --pids-limit=512 \
    --env GOMODCACHE=/home/nonroot/go/pkg/mod --env GOCACHE=/home/nonroot/.cache/go-build \
    "${mounts[@]}" "$image" dev-environment-check)
  probes+=("$probe")
  printf '%s %s initial=created\n' "$mode" "$probe" >> "$run/access-probes.txt"

  if "${engine[@]}" start --attach "$probe" > "$run/$mode-access.txt" 2>&1; then
    printf '%s Go caches incorrectly accepted.\n' "$mode" >&2
    exit 1
  fi

  grep -F 'Go cache unavailable: GOMODCACHE' "$run/$mode-access.txt"
  "${engine[@]}" inspect --format '{{.Id}} {{.State.Status}} exit={{.State.ExitCode}}' "$probe" >> "$run/access-probes.txt"
  "${engine[@]}" rm "$probe" >/dev/null
done

old=${labs[0]}
"${engine[@]}" stop --time 10 "$old" >/dev/null
"${engine[@]}" rm "$old" >/dev/null
printf '%s removed-for-recreation\n' "$old" > "$run/replaced-subject.txt"
workspace=$run/a
DEV_PODMAN_EVENTS_SINCE=$(date -u +%FT%TZ) devcontainer up --workspace-folder "$workspace" \
  --config "$repo/.devcontainer/devcontainer.json" --override-config "$run/a-config.json" \
  --docker-path "$repo/.devcontainer/host/startup-podman.sh" --docker-compose-path /usr/bin/false \
  --id-label "devcontainer.local_folder=$workspace" --id-label "devcorator.cache-test=$owner" \
  > "$run/recreated-up.json" 2> "$run/recreated-up.log"
replacement=$(jq -er '.containerId' "$run/recreated-up.json")
labs[0]=$replacement
[[ "$replacement" != "$old" ]]
"${engine[@]}" inspect "$replacement" > "$run/recreated-inspect.json"
# The command substitution below runs only in the replacement container.
# shellcheck disable=SC2016
"${engine[@]}" exec --workdir "$workspace" --env GOPROXY=off --env GOSUMDB=off --env CGO_ENABLED=0 \
  "$replacement" bash -c 'set -euo pipefail; go mod download -json; sha256sum -c export-sha256.txt; go build -x -o recreated-result .; test "$(./recreated-result)" = shared-cache-ok; go test -count=1 -v .' \
  > "$run/recreation-reuse.txt" 2>&1
export_path=$(< "$run/a/export-path.txt")
grep -F "packagefile $module=$export_path" "$run/recreation-reuse.txt"

if grep -E '/compile ' "$run/recreation-reuse.txt"; then
  printf 'Expected populated build-artifact reuse after recreation.\n' >&2
  exit 1
fi

"${engine[@]}" volume inspect devcorator-go-modules devcorator-go-build-v1 > "$run/volumes-after.json"
jq -S '[.[] | {Name,Mountpoint,CreatedAt,Labels,Options,UID,GID}]' "$run/volumes-before.json" > "$run/volume-identity-before.json"
jq -S '[.[] | {Name,Mountpoint,CreatedAt,Labels,Options,UID,GID}]' "$run/volumes-after.json" > "$run/volume-identity-after.json"
cmp "$run/volume-identity-before.json" "$run/volume-identity-after.json"

for name in devcorator-go-modules devcorator-go-build-v1; do
  root=$("${engine[@]}" volume inspect --format '{{.Mountpoint}}' "$name")
  stat -c '%a %u:%g %n' "$root" >> "$run/root-access-after.txt"
done

cmp "$run/root-access-before.txt" "$run/root-access-after.txt"
[[ $(stat -c '%a %u:%g' "$DEV_PODMAN_SOCKET") == "$socket_before" ]]
printf 'PASS: named paths, independent consumers, overlapping Go tests, artifact reuse after recreation, access rejection and retained caches.\n'
