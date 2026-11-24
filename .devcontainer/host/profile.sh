#!/usr/bin/env bash
# Host-only bootstrap and exact-ID entry for the named profile environments.
set -euo pipefail

if [[ $# -lt 3 || $# -gt 4 || ( "$1" != up && "$1" != enter ) ||
  ( "$2" != authoring && "$2" != verification ) ]]; then
  printf 'Usage: bash .devcontainer/host/profile.sh up authoring|verification /absolute/config-directory [override-config]\n       bash .devcontainer/host/profile.sh enter authoring|verification container-id\n' >&2
  exit 2
fi

repo=$(realpath -e -- "$(dirname -- "${BASH_SOURCE[0]}")/../..")
cd "$repo"
source .devcontainer/host/setup.sh
config="$repo/.devcontainer/profile-$2/devcontainer.json"
provider=(--workspace-folder "$repo" --config "$config"
  --docker-path "$repo/.devcontainer/host/startup-podman.sh"
  --docker-compose-path /usr/bin/false)

if [[ "$1" == up ]]; then
  source .devcontainer/setup-profile-host.sh "$3"

  if [[ -n ${4:-} ]]; then
    override=$(realpath -e -- "$4")
    [[ -f "$override" ]] || { printf 'Override must be an existing configuration file.\n' >&2; exit 2; }
    provider+=(--override-config "$override")
  fi

  export DEV_PODMAN_EVENTS_SINCE
  DEV_PODMAN_EVENTS_SINCE=$(date -u +%FT%TZ)
  exec devcontainer up "${provider[@]}" --id-label "devcontainer.local_folder=$repo" \
    --id-label "devcontainer.config_file=$config"
fi

if [[ $# != 3 || ! "$3" =~ ^[a-f0-9]{64}$ ]]; then
  printf 'Entry requires the full saved container ID.\n' >&2
  exit 2
fi

identity=$(podman inspect --format '{{index .Config.Labels "devcontainer.local_folder"}}|{{index .Config.Labels "devcontainer.config_file"}}' "$3")

if [[ "$identity" != "$repo|$config" ]]; then
  printf 'Container does not match this checkout and selected named configuration: %s\n' "$3" >&2
  exit 1
fi

exec devcontainer exec "${provider[@]}" --container-id "$3" bash
