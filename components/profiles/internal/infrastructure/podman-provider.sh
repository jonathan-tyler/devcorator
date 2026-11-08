#!/bin/sh
set -eu

# The CLI's non-BuildKit route otherwise overwrites one engine-global staging tag.
content_tag=devcorator-feature-content-$(basename "$(dirname "$0")" | tr '[:upper:]' '[:lower:]')
content_source=false
remaining=$#

while [ "$remaining" -gt 0 ]; do
  argument=$1
  shift

  case "$argument" in
    dev_container_feature_content_temp) argument=$content_tag ;;
    _DEV_CONTAINERS_FEATURE_CONTENT_SOURCE=dev_container_feature_content_temp)
      content_source=true
      argument=_DEV_CONTAINERS_FEATURE_CONTENT_SOURCE=$content_tag ;;
  esac

  set -- "$@" "$argument"
  remaining=$((remaining - 1))
done

if [ "$1" = build ]; then
  shift

  # The CLI also embeds the content image in its first FROM, ahead of the project stage.
  if [ "$content_source" = true ]; then
    set -- --from "$content_tag" "$@"
  fi

  exec podman build --jobs=1 --memory=512m "$@"
fi

exec podman "$@"
