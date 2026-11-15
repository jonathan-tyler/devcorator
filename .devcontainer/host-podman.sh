#!/usr/bin/env bash
# Host-only Dev Container CLI provider; engine authority remains with local Podman.
set -euo pipefail
provider_file=$(realpath "${BASH_SOURCE[0]}")
provider_directory=$(dirname "$provider_file")

# shellcheck source=.devcontainer/podman-event-args.sh
source "$provider_directory/podman-event-args.sh"
exec podman "${podman_args[@]}"
