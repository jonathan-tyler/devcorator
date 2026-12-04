#!/bin/sh
set -eu
engine=${DEVCORATOR_DOCKER_PATH:-podman}

# Image-based Feature builds have no native project build options. Retain the
# existing staged-build bounds without changing the CLI's named contexts.
case "${1:-} ${2:-}" in
  'buildx build')
    shift 2
    exec "$engine" buildx build --jobs=1 --memory=512m "$@"
    ;;
  'build '*) ;;
  *) exec "$engine" "$@" ;;
esac

# The CLI's plain-build fallback uses a fixed engine-global staging tag. Scope
# its alias to the staged definition to avoid replacing unrelated images.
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

shift

# Resolve the CLI's content FROM without replacing any project build stage.
if [ "$content_source" = true ]; then
  set -- --build-context "dev_container_feature_content_temp=container-image://$content_tag" "$@"
fi

exec "$engine" build --jobs=1 --memory=512m "$@"
