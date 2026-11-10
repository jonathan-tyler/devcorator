#!/usr/bin/env bash
# Native up resolves podman through PATH; reuse the host provider without recursive lookup.
set -euo pipefail

exec env PATH="${PROFILE_TRIAL_HOST_PATH:?Original physical-host PATH is required}" \
  "${PROFILE_TRIAL_STARTUP_PROVIDER:?Host startup provider is required}" "$@"
