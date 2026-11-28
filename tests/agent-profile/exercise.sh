#!/usr/bin/env bash
# Development-lab-only: apply selected synthetic input with the real native executable.
set -euo pipefail

repo=$(realpath "$(dirname "${BASH_SOURCE[0]}")/../..")
cd "$repo"
[[ -f /run/.containerenv && "$HOME" == /home/nonroot ]]
: "${AGENT_CONFIG_ROOT:?Select the synthetic mounted configuration root explicitly}"
: "${AGENT_PROOF_DIR:?Select a new owned directory below tests/output explicitly}"
: "${OVERLAY_PROFILE_BINARY:?Build the committed executable inside this lab first}"
[[ "$AGENT_CONFIG_ROOT" == /home/nonroot/.config/devcorator ]]
[[ "$AGENT_PROOF_DIR" == "$repo/tests/output/"* && ! -e "$AGENT_PROOF_DIR" ]]
mkdir "$AGENT_PROOF_DIR"
run=$AGENT_PROOF_DIR
workspace=$run/target-project
owner=$(basename "$run")
[[ "$owner" =~ ^devcorator-[a-zA-Z0-9][a-zA-Z0-9_.-]*$ ]]
export AGENT_TEST_OWNER=$owner
base=registry.access.redhat.com/hi/core-runtime@sha256:c6126191efaf01758b5d4ef1ce35e4f5cce5fa994ca0e9168c8699d4e46d7a5f
sentinel=

finish() {
  local code=$?
  local id
  local ids
  local sentinel_state

  trap - EXIT

  ids=$(podman ps -aq --no-trunc --filter "label=devcorator.agent-proof=$owner") || code=1

  for id in $ids; do
    if podman rm -f "$id" >/dev/null; then
      printf 'Disposable native target removed: %s\n' "$id"
    else
      printf 'Failed to remove disposable native target: %s\n' "$id" >&2
      code=1
    fi
  done

  if [[ -n "$sentinel" ]]; then
    sentinel_state=$(podman inspect --format '{{.State.Status}}' "$sentinel") || code=1

    if [[ "$sentinel_state" != created ]]; then
      printf 'Owned sentinel changed unexpectedly: %s state=%s\n' "$sentinel" "$sentinel_state" >&2
      code=1
    else
      printf 'Unchanged owned sentinel: %s; removing only this disposable sentinel\n' "$sentinel"
    fi

    podman rm "$sentinel" >/dev/null || code=1
  fi

  podman image exists "$base" || code=1
  printf 'Native proof output: %s; cleanup exit=%s; shared images/cache retained\n' "$run" "$code"
  exit "$code"
}

trap finish EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

[[ -f "$AGENT_CONFIG_ROOT/config.jsonc" && -f "$AGENT_CONFIG_ROOT/overlay-profiles/agent/devcontainer.json" ]]
find "$AGENT_CONFIG_ROOT" -type f -exec sha256sum {} + | sort > "$run/source-before.sha256"
git rev-parse HEAD > "$run/source-revision.txt"
sha256sum "$OVERLAY_PROFILE_BINARY" > "$run/binary.sha256"
go version -m "$OVERLAY_PROFILE_BINARY" > "$run/binary-build.txt"
mkdir -p "$workspace/.devcontainer"
fixture=tests/agent-features/fixture/target-project/.devcontainer
CGO_ENABLED=0 go build -o "$workspace/.devcontainer/agent-capabilities" ./tests/agent-profile/capabilities
CGO_ENABLED=0 go test -c -tags=target -o "$workspace/.devcontainer/capability-failures" ./tests/agent-profile/capabilities
podman build --memory=512m --jobs=1 --build-arg "USER_UID=$(id -u)" \
  --build-arg "USER_GID=$(id -g)" --build-arg "FIXTURE_OWNER=$owner" \
  -t "$owner-base" -f "$fixture/Containerfile" "$fixture" > "$run/base-build.log" 2>&1
jq --arg image "$owner-base" --arg owner "$owner" \
  'del(.build) + {image:$image} | .runArgs += ["--label=devcorator.agent-proof="+$owner]' \
  "$fixture/devcontainer.json" > "$workspace/.devcontainer/devcontainer.json"
find "$workspace" -type f -exec sha256sum {} + | sort > "$run/project-before.sha256"
{
  printf 'Profile fragment: %s\n' "$AGENT_CONFIG_ROOT/overlay-profiles/agent/devcontainer.json"
  jq . "$AGENT_CONFIG_ROOT/overlay-profiles/agent/devcontainer.json"
  printf 'Local Feature metadata and payload identities:\n'
  find "$AGENT_CONFIG_ROOT/overlay-profiles/agent/features" -type f -exec sha256sum {} + | sort
} > "$run/profile-inputs.txt"

sentinel=$(podman create --name "$owner-sentinel" "$base")
printf 'Native target: initial=absent owner=%s workspace=%s profile=%s\n' \
  "$owner" "$workspace" "$AGENT_CONFIG_ROOT/overlay-profiles/agent"
"$OVERLAY_PROFILE_BINARY" up --workspace-folder "$workspace" --overlay "$AGENT_CONFIG_ROOT/overlay-profiles/agent" \
  > "$run/up.json" 2> "$run/up.log"
id=$(jq -er .containerId "$run/up.json")
[[ "$id" =~ ^[0-9a-f]{64}$ ]]
printf 'Native target ID: %s\n' "$id"
podman inspect "$id" | jq '.[0] | {Id,Image,Mounts,User:.Config.User,Labels:.Config.Labels,HostConfig}' > "$run/identity.json"
jq -e --arg id "$id" --arg workspace "$workspace" '
  .Id == $id and .Labels["devcontainer.local_folder"] == $workspace and
  .Labels["devcontainer.config_file"] == ($workspace + "/.devcontainer/devcontainer.json") and
  (.Mounts | length) == 1 and .Mounts[0].Source == $workspace and
  .Mounts[0].Destination == $workspace and
  .User == "nonroot" and .HostConfig.Privileged == false and
  .HostConfig.Memory == 1073741824 and .HostConfig.PidsLimit == 256
' "$run/identity.json" >/dev/null

effective=$(jq -er '.Labels["devcorator.effective"]' "$run/identity.json")
config=$(jq -er '.Labels["devcorator.effective-config"]' "$run/identity.json")
[[ "$effective" == /* && "$config" == "$effective/.devcontainer/devcontainer.json" ]]
devcontainer exec --workspace-folder "$effective" --config "$config" --container-id "$id" \
  --docker-path "$effective/podman-provider" --docker-compose-path /usr/bin/false \
  .devcontainer/agent-capabilities | tee "$run/assert.log"
devcontainer exec --workspace-folder "$effective" --config "$config" --container-id "$id" \
  --docker-path "$effective/podman-provider" --docker-compose-path /usr/bin/false \
  .devcontainer/capability-failures -test.v | tee "$run/failures.log"
find "$AGENT_CONFIG_ROOT" -type f -exec sha256sum {} + | sort > "$run/source-after.sha256"
cmp "$run/source-before.sha256" "$run/source-after.sha256"
find "$workspace" -type f -exec sha256sum {} + | sort > "$run/project-after.sha256"
cmp "$run/project-before.sha256" "$run/project-after.sha256"
[[ ! -e "$HOME/.config/devcorator/agent.conf" && ! -e /usr/local/bin/opencode ]]
printf 'PASS: native application, tools, rendered ownership, source preservation and no self-application\n'
