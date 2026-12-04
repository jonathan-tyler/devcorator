#!/usr/bin/env bash
# Fixture-only engine adapter. Keep actual native builds on the real rootless Podman.
set -euo pipefail

: "${COMPATIBILITY_PODMAN:?Supply the original Podman executable}"
: "${FEATURE_OWNER:?Supply the exclusive build owner}"
: "${FEATURE_OUTPUT:?Supply the owned output directory}"
engine=$COMPATIBILITY_PODMAN
claims=$FEATURE_OUTPUT/build-tag-claims.txt
label=devcorator.compatibility

if [[ $1 == --dispose-fixture-tags ]]; then
  owned_tags=$(sort -u "$claims")

  while IFS= read -r tag; do
    [[ -n "$tag" ]] || continue
    code=0
    "$engine" image exists "$tag" || code=$?

    case "$code" in
      0)
        binding=$("$engine" image inspect --format '{{.Id}} {{index .Labels "devcorator.compatibility"}}' "$tag")
        read -r id owner <<< "$binding"
        [[ "$id" =~ ^[a-f0-9]{64}$ && "$owner" == "$FEATURE_OWNER" ]] || {
          printf 'Refusing to untag %s: unverified owner or image ID.\n' "$tag" >&2
          exit 1
        }
        "$engine" image untag "$id" "$tag" ;;
      1) ;;
      *) exit "$code" ;;
    esac

    code=0
    "$engine" image exists "$tag" || code=$?
    [[ "$code" == 1 ]]
    printf 'Absent owned build tag: %s\n' "$tag"
  done <<< "$owned_tags"

  exit 0
fi

build=()

if [[ $1 == build ]]; then
  build=(build)
  shift
elif [[ $1 == buildx && ${2:-} == build ]]; then
  build=(buildx build)
  shift 2
else
  exec "$engine" "$@"
fi

# A per-run image label prevents scoped scratch and project tags becoming aliases
# of images from other runs, even when their payload bytes match.
args=("$@")

while (($#)); do
  case "$1" in
    -t|--tag) tag=$2; shift 2 ;;
    --tag=*) tag=${1#--tag=}; shift ;;
    *) shift; continue ;;
  esac

  if [[ "$tag" != */* ]]; then
    tag=localhost/$tag
  fi

  if [[ "$tag" != *:* ]]; then
    tag=$tag:latest
  fi

  if [[ "$tag" == localhost/dev_container_feature_content_temp:latest ]]; then
    printf 'Refusing to build into the shared scratch tag: %s\n' "$tag" >&2
    exit 1
  fi

  code=0
  "$engine" image exists "$tag" || code=$?

  case "$code" in
    0)
      owner=$("$engine" image inspect --format '{{index .Labels "devcorator.compatibility"}}' "$tag")
      if [[ "$owner" != "$FEATURE_OWNER" ]] || ! grep -Fxq -- "$tag" "$claims"; then
        printf 'Refusing to replace an unowned tag: %s\n' "$tag" >&2
        exit 1
      fi ;;
    1) printf '%s\n' "$tag" >> "$claims" ;;
    *) exit "$code" ;;
  esac
done

exec "$engine" "${build[@]}" --label "$label=$FEATURE_OWNER" "${args[@]}"
