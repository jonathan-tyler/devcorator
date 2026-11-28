#!/usr/bin/env bash
# Host-only: real named launch/entry proof; all worker assertions use explicit exec.
# Child shells, not the host, expand the quoted assertion commands.
# shellcheck disable=SC2016
set -euo pipefail

repo=$(realpath "$(dirname "${BASH_SOURCE[0]}")/../..")
cd "$repo"
mkdir -p tests/output
run=$(mktemp -d "$repo/tests/output/profiles.XXXXXX")
printf 'Verification output: %s\n' "$run"
mkdir -p "$run/selected data/overlay-profiles/synthetic/files" "$run/xdg/devcorator" "$run/home/.config/devcorator"
printf '{}\n' > "$run/selected data/config.jsonc"
printf '{"name":"synthetic","features":{"./files":{}}}\n' > "$run/selected data/overlay-profiles/synthetic/devcontainer.json"
printf 'must-not-apply\n' > "$run/selected data/overlay-profiles/synthetic/files/.profile-payload"
printf 'preserve-outside-selected-source\n' > "$run/sentinel"
cp "$run/sentinel" "$run/sentinel.before"
unset DEV_CONFIG_SOURCE

# Exercise selection without looking at the caller's home or personal configuration.
env -u DEV_CONFIG_SOURCE XDG_CONFIG_HOME="$run/xdg" bash -c \
  'source .devcontainer/setup-profile-host.sh && test "$DEV_CONFIG_SOURCE" = "$XDG_CONFIG_HOME/devcorator"'
env -u DEV_CONFIG_SOURCE -u XDG_CONFIG_HOME HOME="$run/home" bash -c \
  'source .devcontainer/setup-profile-host.sh && test "$DEV_CONFIG_SOURCE" = "$HOME/.config/devcorator"'
source .devcontainer/setup-profile-host.sh "$run/selected data"
[[ "$DEV_CONFIG_SOURCE" == "$run/selected data" ]]

if bash .devcontainer/setup-profile-host.sh relative/path > "$run/relative.log" 2>&1; then
  printf 'Relative source incorrectly accepted.\n' >&2
  exit 1
fi

if DEV_CONFIG_SOURCE="$run/missing" bash .devcontainer/setup-profile-host.sh --check > "$run/missing.log" 2>&1; then
  printf 'Missing source incorrectly accepted.\n' >&2
  exit 1
fi

[[ ! -e "$run/missing" ]]
grep -F 'no host directory was created' "$run/missing.log"

if [[ ${1:-} == --selection-only ]]; then
  printf 'PASS: explicit, XDG, fallback, spaces, relative and missing source selection.\n'
  exit 0
fi

: "${DEV_TEST_OWNER:?Supply a unique proof owner via DEV_TEST_OWNER}"
# shellcheck source=.devcontainer/host/setup.sh
source .devcontainer/host/setup.sh
engine=(podman --remote --url "$CONTAINER_HOST")
provider=(--workspace-folder "$repo" --docker-path "$repo/.devcontainer/host/startup-podman.sh" --docker-compose-path /usr/bin/false)
owned_modes=()
image_probe=
socket_before=$(stat -c '%a %u:%g' "$DEV_PODMAN_SOCKET")

finish() {
  local exit_code=$?
  local id mode

  trap - EXIT

  if [[ -n "$image_probe" ]]; then
    "${engine[@]}" rm -f "$image_probe" >/dev/null || exit_code=1
  fi

  # Recover only exact invocation labels if CLI startup failed before returning its ID.
  for mode in "${owned_modes[@]}"; do
    id=$("${engine[@]}" ps -aq --no-trunc --filter "label=devcorator.verification=$DEV_TEST_OWNER-$mode") || exit_code=1

    if [[ -n "$id" ]]; then
      "${engine[@]}" stop "$id" >/dev/null || exit_code=1
      "${engine[@]}" inspect --format '{{.Id}} {{.State.Status}}' "$id" >> "$run/final-states.txt" || exit_code=1
      [[ $("${engine[@]}" inspect --format '{{.State.Status}}' "$id") == exited ]] || exit_code=1
    fi
  done

  cmp "$run/sentinel.before" "$run/sentinel" || exit_code=1
  [[ $(stat -c '%a %u:%g' "$DEV_PODMAN_SOCKET") == "$socket_before" ]] || exit_code=1
  printf 'Subject final states (stopped-retained):\n'

  if [[ -f "$run/final-states.txt" ]]; then
    cat "$run/final-states.txt"
  fi

  exit "$exit_code"
}

trap finish EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

for mode in authoring verification; do
  config="$repo/.devcontainer/profile-$mode/devcontainer.json"
  labels=(--id-label "devcontainer.local_folder=$repo" --id-label "devcorator.verification=$DEV_TEST_OWNER-$mode")
  [[ -z $("${engine[@]}" ps -aq --filter "label=devcorator.verification=$DEV_TEST_OWNER-$mode") ]]
  owned_modes+=("$mode")
  printf 'Subject: workspace=%s config=%s initial=absent owner=%s\n' "$repo" "$config" "$DEV_TEST_OWNER-$mode" | tee "$run/$mode-subject.txt"

  # The CLI must reject a missing source before a bind mount can create anything.
  if DEV_CONFIG_SOURCE="$run/missing" devcontainer up "${provider[@]}" --config "$config" "${labels[@]}" > "$run/$mode-missing.log" 2>&1; then
    printf 'Named launch incorrectly accepted a missing source.\n' >&2
    exit 1
  fi

  [[ ! -e "$run/missing" ]]
  [[ -z $("${engine[@]}" ps -aq --filter "label=devcorator.verification=$DEV_TEST_OWNER-$mode") ]]
  grep -F 'no host directory was created' "$run/$mode-missing.log"
  export DEV_PODMAN_EVENTS_SINCE
  DEV_PODMAN_EVENTS_SINCE=$(date -u +%FT%TZ)
  devcontainer up "${provider[@]}" --config "$config" "${labels[@]}" > "$run/$mode-up.json" 2> "$run/$mode-up.log"
  id=$(jq -er '.containerId' "$run/$mode-up.json")
  printf 'ID: %s\n' "$id" | tee -a "$run/$mode-subject.txt"
  "${engine[@]}" inspect "$id" > "$run/$mode-inspect.json"
  writable=true

  if [[ "$mode" == verification ]]; then
    writable=false
  fi

  jq -e --arg repo "$repo" --arg source "$DEV_CONFIG_SOURCE" --arg socket "$DEV_PODMAN_SOCKET" --argjson rw "$writable" '
    .[0] | (.Mounts | length) == 5 and
    any(.Mounts[]; .Source == $repo and .Destination == $repo and .RW) and
    any(.Mounts[]; .Source == $socket and .Destination == "/run/podman/podman.sock" and .RW == false) and
    any(.Mounts[]; .Source == $source and .Destination == "/home/nonroot/.config/devcorator" and .RW == $rw) and
    any(.Mounts[]; .Type == "volume" and .Name == "devcorator-go-modules" and .Destination == "/home/nonroot/go/pkg/mod" and .RW) and
    any(.Mounts[]; .Type == "volume" and .Name == "devcorator-go-build-v1" and .Destination == "/home/nonroot/.cache/go-build" and .RW) and
    .HostConfig.Privileged == false and .HostConfig.Memory == 4294967296 and
    .HostConfig.NanoCpus == 2000000000 and .HostConfig.PidsLimit == 512 and
    .Config.Annotations["io.podman.annotations.userns"] == "keep-id" and
    (.HostConfig.SecurityOpt | map(split(",")[]) |
      index("no-new-privileges") != null and index("label=disable") != null)
  ' "$run/$mode-inspect.json" >/dev/null

  devcontainer exec "${provider[@]}" --config "$config" --container-id "$id" bash -c '
    set -euo pipefail
    test "$(id -u)" = "$1"; test "$(id -g)" = "$2"
    test "$PWD" = "$3"; test "$HOME" = /home/nonroot
    test "$XDG_CONFIG_HOME" = /home/nonroot/.config
    test -f "$XDG_CONFIG_HOME/devcorator/config.jsonc"
    test -f "$XDG_CONFIG_HOME/devcorator/overlay-profiles/synthetic/files/.profile-payload"
    test ! -e "$HOME/.profile-payload"
    test ! -e /usr/local/bin/synthetic-must-not-install
    dev-environment-check
    go version; gopls version; node --version; devcontainer --version
    dev-podman info --format "{{.Host.Hostname}} {{.Host.Security.Rootless}}"
    test "$(dev-podman inspect --format "{{.Id}}" "$4")" = "$4"
    readlink /proc/self/ns/user
    cat /proc/self/uid_map /proc/self/gid_map
    grep -E "^NoNewPrivs:[[:space:]]+1$" /proc/self/status
  ' _ "$DEV_UID" "$DEV_GID" "$repo" "$id" > "$run/$mode-entry.log" 2>&1
  "${engine[@]}" info --format '{{.Host.Hostname}} {{.Host.Security.Rootless}}' > "$run/host-engine.txt"
  grep -Fx "$(< "$run/host-engine.txt")" "$run/$mode-entry.log"

  if [[ "$mode" == authoring ]]; then
    devcontainer exec "${provider[@]}" --config "$config" --container-id "$id" bash -c \
      'printf "authored-through-mount\n" > "$XDG_CONFIG_HOME/devcorator/overlay-profiles/synthetic/authoring-marker"'
    [[ $(< "$DEV_CONFIG_SOURCE/overlay-profiles/synthetic/authoring-marker") == authored-through-mount ]]
  else
    find "$DEV_CONFIG_SOURCE" -type f -exec sha256sum {} + | sort > "$run/before.sha256"

    if devcontainer exec "${provider[@]}" --config "$config" --container-id "$id" bash -c \
      'printf "forbidden\n" > "$XDG_CONFIG_HOME/devcorator/overlay-profiles/synthetic/authoring-marker"' > "$run/write-refused.log" 2>&1; then
      printf 'Verification mount incorrectly permitted writing.\n' >&2
      exit 1
    fi

    grep -F 'Read-only file system' "$run/write-refused.log"
    find "$DEV_CONFIG_SOURCE" -type f -exec sha256sum {} + | sort > "$run/after.sha256"
    cmp "$run/before.sha256" "$run/after.sha256"
  fi

  image=$("${engine[@]}" inspect --format '{{.Image}}' "$id")
  image_probe=$("${engine[@]}" create --network none --label "devcorator.verification=$DEV_TEST_OWNER-image" "$image" bash -c \
    'test ! -e /home/nonroot/.config/devcorator && test ! -e /home/nonroot/.profile-payload && test ! -e /usr/local/bin/synthetic-must-not-install')
  printf 'Image probe: %s image=%s\n' "$image_probe" "$image" >> "$run/image-probes.txt"
  "${engine[@]}" start -a "$image_probe"
  [[ $("${engine[@]}" inspect --format '{{.State.ExitCode}}' "$image_probe") == 0 ]]
  "${engine[@]}" rm "$image_probe" >/dev/null
  image_probe=
done

printf 'PASS: named launch, entry, scoped mounts, data access, image exclusion and preservation.\n'
