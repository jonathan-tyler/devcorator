#!/usr/bin/env bash
# Container-scoped: the actual selected Feature client shares loopback with a sibling server.
set -euo pipefail

[[ -f /run/.containerenv ]]
run=$1
port=$2
phase=$3
pin=components/overlayprofiles/internal/core/devcontainer-cli-version.txt
expected=${DEV_TEST_CLI_VERSION:-$(<"$pin")}

if [[ -n ${DEV_TEST_CLI_DIR:-} ]]; then
  export PATH="$DEV_TEST_CLI_DIR:$PATH"
fi

native=$(type -P devcontainer)
[[ $("$native" --version) == "$expected" ]]
[[ "$phase" == publish || "$phase" == restart ]]
printf 'Feature client: %s version=%s phase=%s\n' "$native" "$expected" "$phase"

config_dir=$run/client-$phase
mkdir "$config_dir" "$config_dir/docker"
export DOCKER_CONFIG=$config_dir/docker REGISTRY_AUTH_FILE=$config_dir/registry-auth.json
unset DEVCONTAINERS_OCI_AUTH NODE_TLS_REJECT_UNAUTHORIZED
printf '{}\n' > "$REGISTRY_AUTH_FILE"
shared_tag=localhost/dev_container_feature_content_temp:latest

shared_binding() {
  local code=0
  dev-podman image exists "$shared_tag" || code=$?
  case "$code" in
    0) dev-podman image inspect --format '{{.Id}} {{json .RepoTags}}' "$shared_tag" ;;
    1) printf 'absent\n' ;;
    *) return "$code" ;;
  esac
}

shared_binding > "$run/shared-before-$phase.txt"

if [[ ${DEV_TEST_ISOLATE_FEATURE_TAG:-0} != 1 && $(<"$run/shared-before-$phase.txt") != absent ]]; then
  printf 'Feature client temporary image already exists; refusing to operate without the isolated fixture path.\n' >&2
  exit 1
fi

node tests/registry/manifest.mjs "http://localhost:$port/v2/" "$run/ready-$phase.json"

if [[ "$phase" == publish ]]; then
  mkdir -p "$run/features/dotfiles"
  cp -R examples/features/dotfiles/. "$run/features/dotfiles/"
  jq 'del(.installsAfter)' examples/features/dotfiles/devcontainer-feature.json > "$run/features/dotfiles/devcontainer-feature.json"
  "$native" features publish "$run/features" --registry "localhost:$port" --namespace synthetic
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
owner=devcorator-$(basename "$run" | tr '[:upper:]' '[:lower:]')-$phase
tag=localhost/$owner-project:latest
export APPLICATION_SUBJECT_NAME=$owner APPLICATION_FIXTURE_OWNER=$owner
export APPLICATION_OWNED_TAGS=$config_dir/image-claims.txt
provider=$config_dir/target-podman
install -m 0700 tests/profile-runtime/fixture/application/target-podman.sh "$provider"
touch "$APPLICATION_OWNED_TAGS"
for owned in "$tag" "localhost/$owner-feature-content:latest"; do
  code=0
  dev-podman image exists "$owned" || code=$?
  [[ "$code" == 1 ]] || { printf 'Cannot claim unused image tag %s (exists exit %s)\n' "$owned" "$code" >&2; exit 1; }
done

require_fresh_container() {
  local selector
  selector=$(dev-podman ps -aq --no-trunc --filter "label=devcorator.registry-consumer=$owner") || return "$?"
  [[ -z "$selector" ]]
}

require_fresh_container

finish() {
  local exit_code=$?
  local owned code id binding ids
  trap - EXIT

  ids=$(dev-podman ps -aq --no-trunc --filter "label=devcorator.registry-consumer=$owner") || exit_code=1

  for id in $ids; do
    if [[ "$id" =~ ^[a-f0-9]{64}$ && $(dev-podman container inspect --format '{{.Id}} {{index .Config.Labels "devcorator.registry-consumer"}}' "$id") == "$id $owner" ]]; then
      dev-podman rm -f "$id" >/dev/null || exit_code=1
      code=0
      dev-podman container exists "$id" || code=$?
      [[ "$code" == 1 ]] || exit_code=1
    else
      printf 'Refusing cleanup of unexpected consumer %s\n' "$id" >&2
      exit_code=1
    fi
  done

  while IFS= read -r owned; do
    if [[ "$owned" != "$tag" && "$owned" != "localhost/$owner-feature-content:latest" ]]; then
      printf 'Refusing cleanup outside the consumer claim: %s\n' "$owned" >&2
      exit_code=1
      continue
    fi

    code=0
    dev-podman image exists "$owned" || code=$?

    if [[ "$code" == 0 ]]; then
      binding=$(dev-podman image inspect --format '{{.Id}} {{index .Labels "devcorator.fixture-owner"}}' "$owned")
      id=${binding%% *}

      if [[ "$binding" != "$id $owner" ]]; then
        printf 'Refusing to untag an unowned image: %s\n' "$owned" >&2
        exit_code=1
        continue
      fi

      dev-podman image untag "$id" "$owned" || exit_code=1
      code=0
      dev-podman image exists "$owned" || code=$?
    fi

    [[ "$code" == 1 ]] || exit_code=1
    printf 'Consumer tag %s: exists exit=%s\n' "$owned" "$code"
  done < "$APPLICATION_OWNED_TAGS"

  shared_binding > "$run/shared-after-$phase.txt" || exit_code=1
  cmp "$run/shared-before-$phase.txt" "$run/shared-after-$phase.txt" || exit_code=1

  exit "$exit_code"
}

trap finish EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
printf 'Feature build uses the fixture provider and a run-owned scratch tag: %s-feature-content\n' "$owner"
"$native" build --workspace-folder "$workspace" --buildkit=never --docker-path "$provider" --docker-compose-path /usr/bin/false \
  --image-name "$tag" --no-cache > "$run/consumer-$phase.json" 2> "$run/consumer-$phase.log"
# Evaluate the file/ownership assertion in the consumer, not in the development lab.
# shellcheck disable=SC2016
dev-podman run --rm --name "$owner-config" --label "devcorator.registry-consumer=$owner" --network=none --cpus=1 --memory=128m --entrypoint /bin/bash "$tag" \
  -c 'test -f /root/.vimrc && test "$(stat -c %u /root/.config/devcorator/example.conf)" = 0 && cat /root/.config/devcorator/example.conf' \
  > "$run/installed-$phase.conf"
[[ $(sha256sum examples/features/dotfiles/target.files/.config/devcorator/example.conf | cut -d' ' -f1) == "$(sha256sum "$run/installed-$phase.conf" | cut -d' ' -f1)" ]]
dev-podman run --rm --name "$owner-vimrc" --label "devcorator.registry-consumer=$owner" --network=none --cpus=1 --memory=128m --entrypoint /bin/bash "$tag" \
  -c 'sha256sum /root/.vimrc' > "$run/installed-vimrc-$phase.sha"
[[ $(cut -d' ' -f1 "$run/installed-vimrc-$phase.sha") == "$(sha256sum examples/features/dotfiles/target.files/.vimrc | cut -d' ' -f1)" ]]
printf 'Real Feature resolution/build: installed synthetic files and ownership match the source payload.\n'
