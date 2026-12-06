#!/usr/bin/env bash
# Host-only: provision the two local runtime caches without mounting or repairing them.
set -euo pipefail

: "${DEV_UID:?Source host/setup.sh first}"
: "${DEV_GID:?Source host/setup.sh first}"
: "${CONTAINER_HOST:?Source host/setup.sh first}"
engine=(podman --remote --url "$CONTAINER_HOST")

if [[ $# != 0 && $# != 2 ]]; then
  printf 'Usage: go-caches.sh [module-volume build-volume]\n' >&2
  exit 1
fi

# Explicit names also let compatible callers provision an isolated cache namespace.
modules=${1:-devcorator-go-modules}
build=${2:-devcorator-go-build-v1}

if [[ "$modules" == "$build" || ! "$modules" =~ ^[a-zA-Z0-9][a-zA-Z0-9_.-]*$ ||
      ! "$build" =~ ^[a-zA-Z0-9][a-zA-Z0-9_.-]*$ ]]; then
  printf 'Choose two distinct local named volumes, not paths.\n' >&2
  exit 1
fi

ownership_flags=()

# Ask the selected client to parse both flags without creating a volume.
# Older clients rely on the local rootless engine's default ownership, verified below.
if "${engine[@]}" volume create --uid 0 --gid 0 --help >/dev/null 2>&1; then
  ownership_flags=(--uid 0 --gid 0)
fi

prepare_cache() (
  set -euo pipefail
  name=$1
  kind=$2
  identity="v1:$DEV_UID:$DEV_GID:keep-id:$kind"

  # --ignore never changes metadata, but Podman can still lose a concurrent create race.
  # A failed create is recoverable only if inspection below recognizes the winner.
  if ! creation=$("${engine[@]}" volume create --ignore "${ownership_flags[@]}" \
    --opt nocopy --label devcorator.cache="$identity" "$name" 2>&1); then
    printf 'Go cache creation did not succeed for %s; validating existing volume before reuse: %s\n' "$name" "$creation" >&2
  fi

  metadata=$("${engine[@]}" volume inspect "$name")

  if ! jq -e --arg identity "$identity" \
    'length == 1 and .[0].Driver == "local" and .[0].Scope == "local" and
     .[0].Labels["devcorator.cache"] == $identity and .[0].Options == {"nocopy":""}' \
    <<< "$metadata" >/dev/null; then
    printf 'Unrecognized/conflicting Go cache volume %s; inspect ownership/options. Do not adopt, remove or repair an active cache.\n' "$name" >&2
    exit 1
  fi

  root=$(jq -er '.[0].Mountpoint' <<< "$metadata")

  if [[ ! -d "$root" || -L "$root" || ! -r "$root" || ! -x "$root" ||
        $(stat -c '%u:%g' "$root") != "$DEV_UID:$DEV_GID" ]]; then
    printf 'Go cache %s is not accessible with the local host UID/GID mapping; select the matching rootless engine/account.\n' "$name" >&2
    exit 1
  fi

  # The stable root inode serializes first use across checkouts without a host lock file.
  exec 8< "$root"
  flock -w 30 8
  marker=$root/.devcorator-cache-ready

  if [[ ! -e "$marker" && ! -L "$marker" ]]; then
    contents=$(find "$root" -mindepth 1 -maxdepth 1 -print -quit)

    if [[ -n "$contents" ]]; then
      printf 'Go cache %s has contents but no initialization record; refusing ownership changes.\n' "$name" >&2
      exit 1
    fi

    # Only an empty, recognized new root is initialized; never recurse into cache data.
    chmod 0700 "$root"
    (umask 077; printf '%s\n' "$identity" > "$marker")
  fi

  if [[ ! -f "$marker" || -L "$marker" || $(< "$marker") != "$identity" ||
        $(stat -c '%a %u:%g' "$root") != "700 $DEV_UID:$DEV_GID" || ! -w "$root" ]]; then
    printf 'Go cache %s has invalid initialization or access; stop consumers and inspect it. No automatic permission repair is performed.\n' "$name" >&2
    exit 1
  fi

  probe=$(mktemp "$root/.access.XXXXXX")
  rm -- "$probe"
  printf 'Go cache ready: %s mapping=%s:%s mode=700\n' "$name" "$DEV_UID" "$DEV_GID"
)

prepare_cache "$modules" modules
prepare_cache "$build" build
