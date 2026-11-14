#!/usr/bin/env bash
set -euo pipefail

socket_url=${CONTAINER_HOST:-unix:///run/podman/podman.sock}

if [[ "$socket_url" != unix:///* ]]; then
  printf 'Use a rootless Podman Unix socket, not %s.\n' "$socket_url" >&2
  exit 1
fi

socket_path=${socket_url#unix://}

if [[ ! -S "$socket_path" || ! -r "$socket_path" || ! -w "$socket_path" ]]; then
  printf 'Podman socket unavailable: %s. Mount the host rootless socket and check keep-id UID mapping; do not broaden permissions.\n' "$socket_path" >&2
  exit 1
fi

if [[ ${1:-} == events ]]; then
  for argument in "${@:2}"; do
    if [[ "$argument" == --since || "$argument" == --since=* ]]; then
      exec podman-remote --url "$socket_url" "$@"
    fi
  done

  # A remote subscription can open after a fast start. Replay from before connecting;
  # the CLI still verifies the real event against its unique workspace/owner labels.
  since=$(date -u +%FT%TZ)
  shift
  exec podman-remote --url "$socket_url" events --since "$since" "$@"
fi

exec podman-remote --url "$socket_url" "$@"
