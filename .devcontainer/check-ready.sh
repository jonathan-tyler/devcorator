#!/usr/bin/env bash
set -euo pipefail

if [[ $(id -u) == 0 || "$HOME" != /home/nonroot || ! -w "$HOME" ]]; then
  printf 'Expected a nonroot session with writable HOME=/home/nonroot. Rebuild with the host UID/GID.\n' >&2
  exit 1
fi

for setting in GOMODCACHE GOCACHE; do
  case "$setting" in
    GOMODCACHE) expected=/home/nonroot/go/pkg/mod ;;
    GOCACHE) expected=/home/nonroot/.cache/go-build ;;
  esac

  # Reject fallback settings before Go can initialize private toolchain cache state.
  if [[ ${!setting:-} != "$expected" || $(go env "$setting") != "$expected" ]] ||
     ! grep -q " $expected " /proc/self/mountinfo ||
     [[ ! -f "$expected/.devcorator-cache-ready" ]] ||
     ! probe=$(mktemp "$expected/.access.XXXXXX"); then
    printf 'Go cache unavailable: %s must use writable mounted %s. Source host/setup.sh, then recreate with the matching UID/GID and keep-id; do not broaden permissions.\n' "$setting" "$expected" >&2
    exit 1
  fi

  rm -- "$probe"
done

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
