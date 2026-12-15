#!/bin/sh
set -eu

engine=$DEVCORATOR_START_EVENT_ENGINE

if [ "${1:-}" = events ]; then
  start_filter=false
  value_for=
  shift

  for argument in "$@"; do
    # Explicit queries belong to Podman, including finite and non-streaming queries.
    case "$argument" in
      --since|--since=*|--until|--until=*|--stream|--stream=*|--) exec "$engine" events "$@" ;;
    esac

    if [ -n "$value_for" ]; then
      if [ "$value_for" = filter ] && [ "$argument" = event=start ]; then
        start_filter=true
      fi

      value_for=
      continue
    fi

    case "$argument" in
      --filter=event=start|-f=event=start) start_filter=true ;;
      --filter|-f) value_for=filter ;;
      --format) value_for=format ;;
    esac
  done

  if [ "$start_filter" = true ]; then
    # Leave filtering, output and streaming to Podman and readiness to the native CLI.
    set -- --since "$DEVCORATOR_START_EVENT_SINCE" "$@"
  fi

  set -- events "$@"
fi

exec "$engine" "$@"
