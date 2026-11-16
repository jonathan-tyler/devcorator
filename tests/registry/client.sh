#!/usr/bin/env bash
# Container-scoped: the actual pinned Feature client shares loopback with a sibling server.
set -euo pipefail

[[ -f /run/.containerenv ]]
run=$1
port=$2
phase=$3
[[ $(devcontainer --version) == 0.90.0 ]]
printf 'Feature client: %s version=%s phase=%s\n' "$(command -v devcontainer)" "$(devcontainer --version)" "$phase"
node tests/registry/manifest.mjs "http://localhost:$port/v2/" "$run/ready-$phase.json"

if [[ "$phase" == publish ]]; then
  mkdir -p "$run/features/dotfiles"
  cp -R examples/features/dotfiles/. "$run/features/dotfiles/"
  jq 'del(.installsAfter)' examples/features/dotfiles/devcontainer-feature.json > "$run/features/dotfiles/devcontainer-feature.json"
  devcontainer features publish "$run/features" --registry "localhost:$port" --namespace synthetic
fi

node tests/registry/manifest.mjs "http://localhost:$port/v2/synthetic/dotfiles/manifests/1.0.0" "$run/manifest-$phase.json"
digest=$(sha256sum "$run/manifest-$phase.json" | cut -d' ' -f1)
printf 'Immutable Feature identity: localhost:%s/synthetic/dotfiles@sha256:%s\n' "$port" "$digest"
workspace=$run/consumer-$phase
mkdir -p "$workspace/.devcontainer"
base=registry.access.redhat.com/hi/core-runtime@sha256:c6126191efaf01758b5d4ef1ce35e4f5cce5fa994ca0e9168c8699d4e46d7a5f
jq -n --arg base "$base" --arg feature "localhost:$port/synthetic/dotfiles@sha256:$digest" \
  --arg workspace "$workspace" \
  '{image:$base,containerUser:"0",remoteUser:"0",workspaceFolder:$workspace,
    workspaceMount:("source="+$workspace+",target="+$workspace+",type=bind"),
    features:{($feature):{}},build:{options:["--memory=2g","--jobs=1"]}}' > "$workspace/.devcontainer/devcontainer.json"
tag=localhost/devcorator-registry-consumer:$(basename "$run" | tr '[:upper:]' '[:lower:]')-$phase

finish() {
  local exit_code=$?
  trap - EXIT

  if dev-podman image exists "$tag"; then
    dev-podman image rm --no-prune "$tag" >/dev/null || exit_code=1
  fi

  if dev-podman image exists localhost/dev_container_feature_content_temp:latest; then
    dev-podman image rm --no-prune localhost/dev_container_feature_content_temp:latest >/dev/null || exit_code=1
  fi

  exit "$exit_code"
}

# The client uses this fixed temporary tag. Require absence before taking ownership of its creation.
if dev-podman image exists localhost/dev_container_feature_content_temp:latest; then
  printf 'Feature client temporary image already exists; refusing to overwrite an unowned tag.\n' >&2
  exit 1
fi

trap finish EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
devcontainer build --workspace-folder "$workspace" --docker-path dev-podman --docker-compose-path /usr/bin/false \
  --image-name "$tag" --no-cache > "$run/consumer-$phase.json" 2> "$run/consumer-$phase.log"
# Evaluate the file/ownership assertion in the consumer, not in the development lab.
# shellcheck disable=SC2016
dev-podman run --rm --network=none --cpus=1 --memory=128m --entrypoint /bin/bash "$tag" \
  -c 'test -f /root/.vimrc && test "$(stat -c %u /root/.config/devcorator/example.conf)" = 0 && cat /root/.config/devcorator/example.conf' \
  > "$run/installed-$phase.conf"
[[ $(sha256sum examples/features/dotfiles/target.files/.config/devcorator/example.conf | cut -d' ' -f1) == "$(sha256sum "$run/installed-$phase.conf" | cut -d' ' -f1)" ]]
dev-podman run --rm --network=none --cpus=1 --memory=128m --entrypoint /bin/bash "$tag" \
  -c 'sha256sum /root/.vimrc' > "$run/installed-vimrc-$phase.sha"
[[ $(cut -d' ' -f1 "$run/installed-vimrc-$phase.sha") == "$(sha256sum examples/features/dotfiles/target.files/.vimrc | cut -d' ' -f1)" ]]
printf 'Real Feature resolution/build: installed synthetic files and ownership match the source payload.\n'
