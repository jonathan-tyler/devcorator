#!/usr/bin/env bash
# Host-only Dev Container CLI provider; engine authority remains with local Podman.
set -euo pipefail
provider_directory=$(dirname "${BASH_SOURCE[0]}")

# shellcheck source=.devcontainer/podman-event-args.sh
source "$provider_directory/podman-event-args.sh"
exec podman "${podman_args[@]}"
