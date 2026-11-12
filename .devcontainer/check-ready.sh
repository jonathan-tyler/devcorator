#!/usr/bin/env bash
set -euo pipefail

if [[ $(id -u) == 0 || "$HOME" != /home/nonroot || ! -w "$HOME" ]]; then
  printf 'Expected a nonroot session with writable HOME=/home/nonroot. Rebuild with the host UID/GID.\n' >&2
  exit 1
fi

if ! rootless=$(dev-podman info --format '{{.Host.Security.Rootless}}'); then
  printf 'Cannot reach Podman. Check the host user socket service and UID mapping; never chmod the socket.\n' >&2
  exit 1
fi

if [[ "$rootless" != true ]]; then
  printf 'Refusing a non-rootless Podman service. Select the host user socket.\n' >&2
  exit 1
fi

printf 'Ready: uid=%s gid=%s HOME=%s rootless=%s socket=%s\n' \
  "$(id -u)" "$(id -g)" "$HOME" "$rootless" "$CONTAINER_HOST"

# Optional availability information cannot defeat engine readiness.
dev-cli-notice || true
