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

provider_file=$(realpath "${BASH_SOURCE[0]}")
provider_directory=$(dirname "$provider_file")

# shellcheck source=.devcontainer/podman-event-args.sh
source "$provider_directory/podman-event-args.sh"
exec podman-remote --url "$socket_url" "${podman_args[@]}"
