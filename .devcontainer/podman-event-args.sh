#!/usr/bin/env bash
# Sourced by the host and socket clients; retain the caller's event query semantics.
podman_args=("$@")

if [[ ${1:-} == events ]]; then
  event_bound=false

  for argument in "$@"; do
    case "$argument" in
      --since|--since=*|--until|--until=*) event_bound=true ;;
    esac
  done

  if [[ "$event_bound" == false ]]; then
    # Replay events emitted while the engine's streaming subscription is opening.
    event_since=${DEV_PODMAN_EVENTS_SINCE:-}

    if [[ -z "$event_since" ]]; then
      event_since=$(date -u +%Y-%m-%dT%H:%M:%S.%NZ) || return "$?"
    fi

    # Consumed by the sourcing client's exec, not by this argument-only helper.
    # shellcheck disable=SC2034
    podman_args=(events --since "$event_since" "${@:2}")
  fi
fi
