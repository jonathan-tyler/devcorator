#!/usr/bin/env bash
# Host-only: provision the two local runtime caches without mounting or repairing them.
set -euo pipefail

: "${DEV_UID:?Source host/setup.sh first}"
: "${DEV_GID:?Source host/setup.sh first}"
: "${CONTAINER_HOST:?Source host/setup.sh first}"
engine=(podman --remote --url "$CONTAINER_HOST")

prepare_cache() (
  set -euo pipefail
  name=$1
  kind=$2
  identity="v1:$DEV_UID:$DEV_GID:keep-id:$kind"

  # Explicit namespace-root ownership maps to the host caller under rootless keep-id.
  # Creation is atomic; --ignore never changes an existing volume's metadata.
  "${engine[@]}" volume create --ignore --uid 0 --gid 0 --opt nocopy \
    --label devcorator.cache="$identity" "$name" >/dev/null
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

prepare_cache devcorator-go-modules modules
prepare_cache devcorator-go-build-v1 build
