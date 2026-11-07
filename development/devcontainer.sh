#!/usr/bin/env bash
set -euo pipefail

repo=$(realpath "$(dirname "${BASH_SOURCE[0]}")/..")
export DEV_UID DEV_GID DEV_PODMAN_SOCKET CONTAINER_HOST
DEV_UID=$(id -u)
DEV_GID=$(id -g)
DEV_PODMAN_SOCKET=${DEV_PODMAN_SOCKET:-${XDG_RUNTIME_DIR:-/run/user/$DEV_UID}/podman/podman.sock}
CONTAINER_HOST=unix://$DEV_PODMAN_SOCKET
unset CONTAINER_CONNECTION DOCKER_HOST

if [[ $(uname -sm) != 'Linux x86_64' || "$DEV_UID" == 0 ]]; then
  printf 'Supported host: local Linux/WSL amd64 with rootless Podman, not root.\n' >&2
  exit 1
fi

if [[ ! -S "$DEV_PODMAN_SOCKET" || ! -r "$DEV_PODMAN_SOCKET" || ! -w "$DEV_PODMAN_SOCKET" ]]; then
  printf 'Podman socket unavailable: %s. Select DEV_PODMAN_SOCKET for your active rootless user service; do not broaden permissions.\n' "$DEV_PODMAN_SOCKET" >&2
  exit 1
fi

if [[ $(stat -c '%u' "$DEV_PODMAN_SOCKET") != "$DEV_UID" ]]; then
  printf 'Select your own rootless Podman socket; its owner must match the host UID.\n' >&2
  exit 1
fi

if [[ $(podman --remote --url "$CONTAINER_HOST" info --format '{{.Host.Security.Rootless}} {{.Host.Arch}}') != 'true amd64' ]]; then
  printf 'Expected a rootless linux/amd64 Podman service.\n' >&2
  exit 1
fi

command=${1:?Usage: development/devcontainer.sh up|exec [Dev Container CLI arguments]}
shift

if [[ "$command" == up ]]; then
  graph=$(podman --remote --url "$CONTAINER_HOST" info --format '{{.Store.GraphRoot}}')
  available=0
  { read -r _; read -r _ _ _ available _; } < <(df -PB1 "$graph")
  memory=0

  while read -r key value _; do
    if [[ "$key" == MemAvailable: ]]; then
      memory=$value
      break
    fi
  done < /proc/meminfo

  if (( available < 10 * 1024 * 1024 * 1024 || memory < 6 * 1024 * 1024 )); then
    printf 'Need at least 10 GiB free Podman storage and 6 GiB available RAM. Do not prune shared resources.\n' >&2
    exit 1
  fi

  printf 'Budget: storage-free=%s bytes RAM-available=%s KiB; serialized build, 4 GiB build/outer, 2 CPUs.\n' \
    "$available" "$memory" >&2
fi

case "$command" in
  up|exec)
    exec devcontainer "$command" --workspace-folder "$repo" \
      --docker-path "$(command -v podman)" --docker-compose-path /usr/bin/false "$@"
    ;;
  *)
    printf 'Use up or exec; shutdown is by the exact container ID returned by up.\n' >&2
    exit 2
    ;;
esac
