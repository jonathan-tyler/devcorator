#!/bin/sh
set -eu
engine=${DEVCORATOR_DOCKER_PATH:-podman}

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

  # Resolve the CLI's content FROM without replacing any project build stage.
  if [ "$content_source" = true ]; then
    set -- --build-context "dev_container_feature_content_temp=container-image://$content_tag" "$@"
  fi

  exec "$engine" build --jobs=1 --memory=512m "$@"
fi

exec "$engine" "$@"
