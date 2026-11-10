#!/usr/bin/env bash
# Host bootstrap provider; all readiness and lifecycle work still belongs to the CLI.
set -euo pipefail

if [[ ${1:-} == events ]]; then
  shift

  # Subscription startup can miss a fast container start. Replay real events since CLI launch;
  # the CLI still matches the new subject's unique owner labels before accepting its event.
  exec podman events --since "${DEV_PODMAN_EVENTS_SINCE:?Set the timestamp before launching the Dev Container CLI}" "$@"
fi

exec podman "$@"
