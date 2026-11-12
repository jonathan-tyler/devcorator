#!/usr/bin/env bash
# Development-lab-only: build Features and assert their behavior in target siblings.
set -euo pipefail

repo=$(realpath "$(dirname "${BASH_SOURCE[0]}")/../..")
cd "$repo"
[[ -f /run/.containerenv && "$HOME" == /home/nonroot ]]
export DEV_UID DEV_GID
DEV_UID=$(id -u)
DEV_GID=$(id -g)

mkdir -p tests/output
run=$(mktemp -d "$repo/tests/output/${AGENT_TEST_OWNER_PREFIX:-devcorator-agent-}features.XXXXXX")
workspace=$run/target-project
mkdir -p "$workspace/.devcontainer"
AGENT_TEST_OWNER=$(basename "$run")
AGENT_TEST_OWNER=${AGENT_TEST_OWNER,,}
export AGENT_TEST_OWNER
base=registry.access.redhat.com/hi/core-runtime@sha256:c6126191efaf01758b5d4ef1ce35e4f5cce5fa994ca0e9168c8699d4e46d7a5f
install -m 0700 components/profiles/internal/infrastructure/podman-provider.sh "$run/podman-provider"
provider=(--workspace-folder "$workspace" --docker-path "$run/podman-provider" --docker-compose-path /usr/bin/false)
labels=(--id-label "devcontainer.local_folder=$workspace" --id-label "devcorator.agent-test=$AGENT_TEST_OWNER")
sentinel=

finish() {
  local exit_code=$?
  local id
  trap - EXIT

  for id in $(podman ps -aq --filter "label=devcorator.agent-test=$AGENT_TEST_OWNER"); do
    podman stop "$id" >/dev/null || exit_code=1
    [[ $(podman inspect --format '{{.State.Status}}' "$id") == exited ]] || exit_code=1
    printf 'Disposable Feature subject: %s stopped; removing\n' "$id"
    podman rm "$id" >/dev/null || exit_code=1
  done

  for id in $(podman images -q --no-trunc --filter "label=devcorator.agent-fixture=$AGENT_TEST_OWNER" --filter dangling=false); do
    podman image rm --no-prune "$id" >/dev/null || exit_code=1
  done

  if [[ -n "$sentinel" ]]; then
    [[ $(podman inspect --format '{{.State.Status}}' "$sentinel") == created ]] || exit_code=1
    podman image exists "$base" || exit_code=1
    printf 'Shared base and unrelated sentinel %s preserved; removing owned sentinel only\n' "$sentinel"
    podman rm "$sentinel" >/dev/null || exit_code=1
  fi

  # The unique workspace contains only our copied synthetic inputs and CLI lockfile.
  if [[ -d "$workspace/.devcontainer/tools-agent" ]]; then
    rm -f "$workspace/.devcontainer/tools-agent/"{install.sh,devcontainer-feature.json,release.env}
    rm -f "$workspace/.devcontainer/tools-agent/repositories/fedora.repo"
    rmdir "$workspace/.devcontainer/tools-agent/repositories" || exit_code=1
    rmdir "$workspace/.devcontainer/tools-agent" || exit_code=1
  fi

  if [[ -d "$workspace/.devcontainer/dotfiles-agent" ]]; then
    rm -f "$workspace/.devcontainer/dotfiles-agent/"{install.sh,devcontainer-feature.json} \
      "$workspace/.devcontainer/dotfiles-agent/target.files/.vimrc" \
      "$workspace/.devcontainer/dotfiles-agent/target.files/.config/devcorator/agent.conf"
    rmdir "$workspace/.devcontainer/dotfiles-agent/target.files/.config/devcorator" \
      "$workspace/.devcontainer/dotfiles-agent/target.files/.config" \
      "$workspace/.devcontainer/dotfiles-agent/target.files" "$workspace/.devcontainer/dotfiles-agent" || exit_code=1
  fi

  rm -f "$workspace/.devcontainer/"{Containerfile,devcontainer.json,devcontainer-lock.json,assert.sh,invalid-inputs.sh,invalid-release.env}
  rmdir "$workspace/.devcontainer" "$workspace" || exit_code=1
  printf 'Agent Feature output: %s; cleanup exit=%s\n' "$run" "$exit_code"
  exit "$exit_code"
}

trap finish EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

profile=examples/profiles/agent/.devcontainer
fixture=tests/agent-features/fixture/target-project/.devcontainer

cp "$fixture/"{Containerfile,assert.sh,invalid-inputs.sh,invalid-release.env} "$workspace/.devcontainer/"
cp -R "$profile/tools-agent" "$profile/dotfiles-agent" "$workspace/.devcontainer/"

# Supply only the test environment around the unchanged native profile selection.
jq --slurpfile profile "$profile/devcontainer.json" '. + $profile[0]' \
  "$fixture/devcontainer.json" > "$workspace/.devcontainer/devcontainer.json"
printf 'Feature subject workspace=%s config=.devcontainer/devcontainer.json initial=absent owner=%s\n' "$workspace" "$AGENT_TEST_OWNER"

sentinel=$(podman create --name "$AGENT_TEST_OWNER-sentinel" "$base")
devcontainer build "${provider[@]}" --buildkit=never --no-cache --image-name "$AGENT_TEST_OWNER" > "$run/build.json" 2> "$run/build.log"
tools_line=$(grep -n -m1 'Agent tools installed:' "$run/build.log" | cut -d: -f1)
dotfiles_line=$(grep -n -m1 'Agent dotfiles installed:' "$run/build.log" | cut -d: -f1)
[[ "$tools_line" -lt "$dotfiles_line" ]]
printf 'Native Feature ordering: tools line=%s before dotfiles line=%s (reverse selection order)\n' "$tools_line" "$dotfiles_line"

# Start the exact built artifact, without a second implicit build or CLI-generated image tag.
jq --arg image "$AGENT_TEST_OWNER" 'del(.build, .features) + {image:$image}' \
  "$workspace/.devcontainer/devcontainer.json" > "$run/run-config.json"
cp "$run/run-config.json" "$workspace/.devcontainer/devcontainer.json"
devcontainer up "${provider[@]}" "${labels[@]}" > "$run/up.json" 2> "$run/up.log"
subject=$(jq -er .containerId "$run/up.json")
printf 'Feature subject ID: %s\n' "$subject"
podman inspect "$subject" | jq '.[0] | {Id,Image,User:.Config.User,Mounts,Tmpfs:.HostConfig.Tmpfs}' > "$run/identity.json"
jq -e --arg workspace "$workspace" \
  '(.Mounts | length) == 1 and .Mounts[0].Source == $workspace and .Mounts[0].Destination == $workspace and (.Tmpfs["/tmp"] | split(",") | contains(["rw", "mode=1777", "size=64m"]))' \
  "$run/identity.json" >/dev/null
devcontainer exec "${provider[@]}" "${labels[@]}" bash .devcontainer/assert.sh | tee "$run/assert.log"

# Root-only invalid installer inputs are an intentional target-sibling engine assertion.
podman exec --user 0 --workdir "$workspace" "$subject" bash .devcontainer/invalid-inputs.sh | tee "$run/invalid-inputs.log"

for feature in tools-agent dotfiles-agent; do
  if devcontainer exec "${provider[@]}" "${labels[@]}" \
    env _REMOTE_USER=nonroot _REMOTE_USER_HOME=/home/nonroot \
    bash ".devcontainer/$feature/install.sh" > "$run/nonroot-$feature.log" 2>&1; then
    printf 'Installer incorrectly accepted nonroot execution: %s\n' "$feature" >&2
    exit 1
  fi
done

grep -F 'require root during build' "$run/nonroot-tools-agent.log"
grep -F 'Expected root during build' "$run/nonroot-dotfiles-agent.log"
diff -r "$profile/tools-agent" "$workspace/.devcontainer/tools-agent"
diff -r "$profile/dotfiles-agent" "$workspace/.devcontainer/dotfiles-agent"
