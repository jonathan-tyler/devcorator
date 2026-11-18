#!/usr/bin/env bash
# Host-only: source this file to select identity/socket; it never dispatches the CLI.
export DEV_UID DEV_GID DEV_PODMAN_SOCKET CONTAINER_HOST
DEV_UID=$(id -u)
DEV_GID=$(id -g)
DEV_PODMAN_SOCKET=${DEV_PODMAN_SOCKET:-${XDG_RUNTIME_DIR:-/run/user/$DEV_UID}/podman/podman.sock}
CONTAINER_HOST=unix://$DEV_PODMAN_SOCKET
unset CONTAINER_CONNECTION DOCKER_HOST

if [[ $(uname -sm) != 'Linux x86_64' || "$DEV_UID" == 0 ]]; then
  printf 'Supported host: local Linux/WSL amd64 with rootless Podman, not root.\n' >&2
  return 1
fi

if [[ ! -S "$DEV_PODMAN_SOCKET" || ! -r "$DEV_PODMAN_SOCKET" || ! -w "$DEV_PODMAN_SOCKET" ]]; then
  printf 'Podman socket unavailable: %s. Select DEV_PODMAN_SOCKET for your active rootless user service; do not broaden permissions.\n' "$DEV_PODMAN_SOCKET" >&2
  return 1
fi

if [[ $(stat -c '%u' "$DEV_PODMAN_SOCKET") != "$DEV_UID" ]]; then
  printf 'Select your own rootless Podman socket; its owner must match the host UID.\n' >&2
  return 1
fi

if [[ $(podman --remote --url "$CONTAINER_HOST" info --format '{{.Host.Security.Rootless}} {{.Host.Arch}}') != 'true amd64' ]]; then
  printf 'Expected a rootless linux/amd64 Podman service.\n' >&2
  return 1
fi

command -v devcontainer >/dev/null || { printf 'Install the host Dev Container CLI first.\n' >&2; return 1; }

# Keep provisioning at the existing setup seam, before the CLI can auto-create volumes.
bash "$(dirname "${BASH_SOURCE[0]}")/go-caches.sh" || return "$?"
