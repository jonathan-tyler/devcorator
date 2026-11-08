#!/usr/bin/env bash
# Host-only consumer of the disposable registry fixture.
set -euo pipefail

: "${FEATURE_REGISTRY:?Run through with-registry.sh}"
: "${FEATURE_CA:?Run through with-registry.sh}"
: "${FEATURE_OUTPUT:?Run through with-registry.sh}"

repo=$(pwd -P)
install -m 0700 components/profiles/internal/infrastructure/podman-provider.sh "$FEATURE_OUTPUT/podman-provider"
outer=
sentinel=
runtime=
tags=()
base=registry.access.redhat.com/hi/core-runtime@sha256:c6126191efaf01758b5d4ef1ce35e4f5cce5fa994ca0e9168c8699d4e46d7a5f
provider=(--workspace-folder "$repo" --docker-path podman --docker-compose-path /usr/bin/false)
labels=(--id-label "devcontainer.local_folder=$repo" --id-label "devcorator.publication=$FEATURE_OWNER")

finish() {
  local exit_code=$?
  trap - EXIT

  if [[ -n "$runtime" ]] && podman container exists "$runtime"; then
    podman rm -f "$runtime" >/dev/null || exit_code=1
  fi

  if [[ -z "$outer" ]]; then
    outer=$(podman ps -aq --filter "label=devcorator.publication=$FEATURE_OWNER" \
      --filter "label=devcontainer.local_folder=$repo")
  fi

  if [[ -n "$outer" ]]; then
    podman stop "$outer" >/dev/null || exit_code=1
    [[ $(podman inspect --format '{{.State.Status}}' "$outer") == exited ]] || exit_code=1
    podman network disconnect "$FEATURE_NETWORK" "$outer" >/dev/null || exit_code=1
    printf 'Development subject: %s stopped-retained, registry network detached\n' "$outer"
  fi

  for tag in "${tags[@]}"; do
    if podman image exists "$tag"; then
      podman image rm --no-prune "$tag" >/dev/null || exit_code=1
    fi
  done

  if [[ -n "$sentinel" ]]; then
    [[ $(podman inspect --format '{{.State.Status}}' "$sentinel") == created ]] || exit_code=1
    podman image exists "$base" || exit_code=1
    printf 'Unrelated sentinel %s and shared base preserved; removing owned sentinel only\n' "$sentinel"
    podman rm "$sentinel" >/dev/null || exit_code=1
  fi

  sha256sum -c "$FEATURE_OUTPUT/sources.sha256" > "$FEATURE_OUTPUT/sources-unchanged.log" || exit_code=1
  printf 'Protected source hashes verified; exercise exit=%s\n' "$exit_code"
  exit "$exit_code"
}

trap finish EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
git ls-files -z -- .devcontainer Containerfile go.mod cmd components architecture examples LICENSE.md THIRD_PARTY_NOTICES.md \
  | xargs -0 sha256sum > "$FEATURE_OUTPUT/sources.sha256"
# Rootless pasta cannot be attached to a bridge after startup; scope the bridge to this subject.
jq --arg repo "$repo" --arg network "$FEATURE_NETWORK" --arg name "$FEATURE_OWNER-outer" \
  '.build.dockerfile = ($repo + "/Containerfile") | .build.context = $repo |
   .runArgs += [("--network=" + $network), ("--name=" + $name)]' \
  .devcontainer/devcontainer.json > "$FEATURE_OUTPUT/outer-config.json"
provider+=(--override-config "$FEATURE_OUTPUT/outer-config.json")
printf 'Development subject: workspace=%s config=%s/outer-config.json base=.devcontainer/devcontainer.json initial=absent owner=%s\n' \
  "$repo" "$FEATURE_OUTPUT" "$FEATURE_OWNER"
[[ -z $(podman ps -aq --filter "label=devcorator.publication=$FEATURE_OWNER" \
  --filter "label=devcontainer.local_folder=$repo") ]]
devcontainer up "${provider[@]}" "${labels[@]}" > "$FEATURE_OUTPUT/outer-up.json" 2> "$FEATURE_OUTPUT/outer-up.log"
outer=$(jq -er .containerId "$FEATURE_OUTPUT/outer-up.json")
printf 'Development subject ID: %s\n' "$outer"
[[ $(podman inspect --format '{{index .Config.Labels "devcorator.publication"}}' "$outer") == "$FEATURE_OWNER" ]]
podman inspect "$outer" | jq '.[0] | {Id,Image,Mounts,User:.Config.User}' > "$FEATURE_OUTPUT/outer-identity.json"
jq -e --arg repo "$repo" 'any(.Mounts[]; .Source == $repo and .Destination == $repo)' \
  "$FEATURE_OUTPUT/outer-identity.json" >/dev/null
devcontainer exec "${provider[@]}" "${labels[@]}" bash tests/container-checks.sh > "$FEATURE_OUTPUT/source-checks.log" 2>&1
devcontainer exec "${provider[@]}" "${labels[@]}" sh -c 'id; devcontainer --version; node --version; go version' \
  > "$FEATURE_OUTPUT/outer-client.txt"
printf 'Host client: uid=%s cli=%s node=%s\n' "$(id -u)" "$(devcontainer --version)" "$(node --version)"
podman pull "$base" > "$FEATURE_OUTPUT/base-pull.log" 2>&1
sentinel=$(podman create --name "$FEATURE_OWNER-sentinel" --label "devcorator.publication=$FEATURE_OWNER-sentinel" "$base")
outer_cli=(podman exec --workdir "$repo" --env "NODE_EXTRA_CA_CERTS=$FEATURE_CA" \
  --env "DOCKER_CONFIG=$FEATURE_OUTPUT/docker" "$outer" devcontainer)

observe() {
  local phase=$1 version=$2 expected=$3
  local ref=$FEATURE_REGISTRY/synthetic/greeting:1
  local canonical digest layer manifest_digest workspace tag
  devcontainer features info manifest "$ref" --output-format json > "$FEATURE_OUTPUT/$phase-cli.json"
  canonical=$(jq -er .canonicalId "$FEATURE_OUTPUT/$phase-cli.json")
  digest=${canonical##*@}
  layer=$(jq -er '.manifest.layers[0].digest' "$FEATURE_OUTPUT/$phase-cli.json")
  jq -e --arg version "$version" \
    '(.manifest.annotations["dev.containers.metadata"] | fromjson | .version) == $version' \
    "$FEATURE_OUTPUT/$phase-cli.json" >/dev/null
  curl --fail --silent --show-error --cacert "$FEATURE_CA" \
    -H 'Accept: application/vnd.oci.image.manifest.v1+json' \
    "https://$FEATURE_REGISTRY/v2/synthetic/greeting/manifests/1" > "$FEATURE_OUTPUT/$phase-manifest.json"
  manifest_digest=sha256:$(sha256sum "$FEATURE_OUTPUT/$phase-manifest.json" | cut -d' ' -f1)
  [[ "$digest" == "$manifest_digest" ]]
  curl --fail --silent --show-error --cacert "$FEATURE_CA" \
    "https://$FEATURE_REGISTRY/v2/synthetic/greeting/blobs/$layer" > "$FEATURE_OUTPUT/$phase-layer.tgz"
  [[ "sha256:$(sha256sum "$FEATURE_OUTPUT/$phase-layer.tgz" | cut -d' ' -f1)" == "$layer" ]]
  [[ $(tar -xOf "$FEATURE_OUTPUT/$phase-layer.tgz" ./message.txt) == "$expected" ]]
  "${outer_cli[@]}" features info manifest "$FEATURE_OUTER_REGISTRY/synthetic/greeting:1" \
    --output-format json > "$FEATURE_OUTPUT/$phase-outer-cli.json"
  [[ $(jq -er .canonicalId "$FEATURE_OUTPUT/$phase-outer-cli.json") == "$FEATURE_OUTER_REGISTRY/synthetic/greeting@$digest" ]]

  workspace=$FEATURE_OUTPUT/$phase
  mkdir -p "$workspace/.devcontainer"
  cp tests/publication/fixture/Containerfile "$workspace/.devcontainer/"
  printf '// Native JSONC Feature profile; no publication-specific schema.\n' > "$workspace/.devcontainer/devcontainer.json"
  jq --arg ref "$ref" '.features = {($ref): {}}' tests/publication/fixture/devcontainer.json \
    > "$workspace/profile.json"

  if [[ "$phase" == new ]]; then
    jq 'del(.name)' "$workspace/profile.json" >> "$workspace/.devcontainer/devcontainer.json"
  else
    jq . "$workspace/profile.json" >> "$workspace/.devcontainer/devcontainer.json"
  fi

  tag=$FEATURE_OWNER-$phase:latest
  tags+=("$tag")
  devcontainer build --workspace-folder "$workspace" --buildkit=never --docker-path "$FEATURE_OUTPUT/podman-provider" --docker-compose-path /usr/bin/false \
    --image-name "$tag" > "$FEATURE_OUTPUT/$phase-build.json" 2> "$FEATURE_OUTPUT/$phase-build.log"
  jq -e --arg ref "$ref" --arg digest "$digest" '.features[$ref].integrity == $digest' \
    "$workspace/.devcontainer/devcontainer-lock.json" >/dev/null
  runtime=$(podman create --name "$FEATURE_OWNER-$phase-payload" --network none --read-only \
    --cpus=1 --memory=128m --pids-limit=64 --security-opt=no-new-privileges --user 65532:65532 \
    --entrypoint /bin/bash "$tag" -c 'printf "%s" "$(</usr/local/share/devcorator-publication/message.txt)"')
  [[ $(podman start --attach "$runtime") == "$expected" ]]
  [[ $(podman inspect --format '{{.State.ExitCode}}' "$runtime") == 0 ]]
  podman rm "$runtime" >/dev/null
  printf 'Disposable payload container: %s removed\n' "$runtime"
  runtime=
  printf '%s: ref=%s immutable=%s layer=%s payload=%s\n' "$phase" "$ref" "$canonical" "$layer" "$expected"
}

cp -R tests/publication/feature "$FEATURE_OUTPUT/feature"
devcontainer features publish "$FEATURE_OUTPUT/feature" \
  --registry "$FEATURE_REGISTRY" --namespace synthetic > "$FEATURE_OUTPUT/publish-old.log" 2>&1
observe old 1.0.0 'Hello from the first revision.'

# A new native semantic version advances the major channel without mutating the old release.
jq '.version = "1.1.0"' "$FEATURE_OUTPUT/feature/devcontainer-feature.json" > "$FEATURE_OUTPUT/changed.json"
mv "$FEATURE_OUTPUT/changed.json" "$FEATURE_OUTPUT/feature/devcontainer-feature.json"
printf 'Hello from the changed revision.\n' > "$FEATURE_OUTPUT/feature/message.txt"
devcontainer features publish "$FEATURE_OUTPUT/feature" \
  --registry "$FEATURE_REGISTRY" --namespace synthetic > "$FEATURE_OUTPUT/publish-new.log" 2>&1
observe new 1.1.0 'Hello from the changed revision.'
[[ $(jq -er .canonicalId "$FEATURE_OUTPUT/old-cli.json") != $(jq -er .canonicalId "$FEATURE_OUTPUT/new-cli.json") ]]
devcontainer features info manifest "$FEATURE_REGISTRY/synthetic/greeting:1.0.0" \
  --output-format json > "$FEATURE_OUTPUT/old-after-update.json"
cmp "$FEATURE_OUTPUT/old-cli.json" "$FEATURE_OUTPUT/old-after-update.json"

# Missing trust must be rejected by the actual Node CLI, not merely by an image pull client.
if env -u NODE_EXTRA_CA_CERTS devcontainer features info manifest "$FEATURE_REGISTRY/synthetic/greeting:1" \
  --output-format json > "$FEATURE_OUTPUT/rejected-trust.log" 2>&1; then
  printf 'Untrusted registry unexpectedly accepted.\n' >&2
  exit 1
fi

grep -Ei 'certificate|self.signed|issuer' "$FEATURE_OUTPUT/rejected-trust.log"
printf 'Rejected resolution: missing fixture CA; set NODE_EXTRA_CA_CERTS to the fixture CA.\n'

jq '.version = "1.2.0"' "$FEATURE_OUTPUT/feature/devcontainer-feature.json" > "$FEATURE_OUTPUT/rejected.json"
mv "$FEATURE_OUTPUT/rejected.json" "$FEATURE_OUTPUT/feature/devcontainer-feature.json"
printf 'This revision must never be published.\n' > "$FEATURE_OUTPUT/feature/message.txt"

if env -u NODE_EXTRA_CA_CERTS devcontainer features publish "$FEATURE_OUTPUT/feature" \
  --registry "$FEATURE_REGISTRY" --namespace synthetic > "$FEATURE_OUTPUT/rejected-publish.log" 2>&1; then
  printf 'Untrusted publication unexpectedly returned success.\n' >&2
  exit 1
fi

grep -Ei 'certificate|self.signed|issuer' "$FEATURE_OUTPUT/rejected-publish.log"
devcontainer features info manifest "$FEATURE_REGISTRY/synthetic/greeting:1" \
  --output-format json > "$FEATURE_OUTPUT/after-rejected-publish.json"
cmp "$FEATURE_OUTPUT/new-cli.json" "$FEATURE_OUTPUT/after-rejected-publish.json"
code=$(curl --silent --show-error --cacert "$FEATURE_CA" -o "$FEATURE_OUTPUT/rejected-version.json" \
  -w '%{http_code}' "https://$FEATURE_REGISTRY/v2/synthetic/greeting/manifests/1.2.0")
[[ "$code" == 404 ]]
printf 'Rejected publication: no fixture CA; major unchanged and 1.2.0 absent (HTTP %s). No publication success recorded.\n' "$code"
