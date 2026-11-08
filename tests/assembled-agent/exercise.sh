#!/usr/bin/env bash
# Host-only: assembled native application, published payloads, lifecycle and runtime auth.
set -euo pipefail

: "${FEATURE_OUTPUT:?Run through verify.sh}"
repo=$(pwd -P)
run=$FEATURE_OUTPUT
owner=$FEATURE_OWNER
outer=
sentinel=
subject=
secret=$owner-auth
base=registry.access.redhat.com/hi/core-runtime@sha256:c6126191efaf01758b5d4ef1ce35e4f5cce5fa994ca0e9168c8699d4e46d7a5f
export PROFILE_IMAGE=localhost/$owner-project:latest
export PROFILE_SUBJECT_NAME=$owner-subject
export TMPDIR=$run/tmp
export REGISTRY_AUTH_FILE=$run/registry-auth.json
provider=(--workspace-folder "$repo" --config "$repo/.devcontainer/devcontainer.json" --docker-path podman --docker-compose-path /usr/bin/false)
labels=(--id-label "devcontainer.local_folder=$repo" --id-label "devcorator.assembled-agent=$owner")

finish() {
  local code=$?
  local id directory
  trap - EXIT

  for id in $(podman ps -aq --filter "label=devcorator.profile=$run/profile"); do
    podman rm -f "$id" >/dev/null || code=1
    ! podman container exists "$id" || code=1
    printf 'Disposable agent subject: %s removed\n' "$id"
  done

  if [[ -n "$sentinel" ]]; then
    podman inspect "$sentinel" > "$run/sentinel.after"
    cmp "$run/sentinel.before" "$run/sentinel.after" || code=1
    podman rm "$sentinel" >/dev/null || code=1
  fi

  if podman secret exists "$secret"; then
    podman secret rm "$secret" >/dev/null || code=1
  fi

  rm -f "$run/dummy-auth.json"

  if [[ -z "$outer" ]]; then
    outer=$(podman ps -aq --filter "label=devcorator.assembled-agent=$owner")
  fi

  if [[ -n "$outer" ]]; then
    podman stop "$outer" >/dev/null || code=1
    [[ $(podman inspect --format '{{.State.Status}}' "$outer") == exited ]] || code=1
    printf 'Development subject: %s stopped-retained\n' "$outer"
  fi

  if podman image exists "$PROFILE_IMAGE"; then
    podman image untag "$PROFILE_IMAGE" || code=1
  fi

  # These trees contain only this invocation's synthetic sources and disposable effective state.
  for directory in "$run/project" "$run/profile" "$run/tmp" "$run/packages"; do
    if [[ -d "$directory" ]]; then
      find "$directory" -type f -delete || code=1
      find "$directory" -type l -delete || code=1
      find "$directory" -depth -type d -exec rmdir -- '{}' \; || code=1
    fi
  done

  sha256sum -c "$run/repository.before" > "$run/repository-unchanged.log" || code=1
  printf 'Assembled agent output=%s cleanup-exit=%s; synthetic secret removed; shared images/cache retained\n' "$run" "$code"
  exit "$code"
}

trap finish EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
git ls-files -z | xargs -0 sha256sum > "$run/repository.before"
mkdir "$run/project" "$run/project/.devcontainer" "$run/profile" "$run/tmp" "$run/packages"
printf '{}\n' > "$REGISTRY_AUTH_FILE"
jq --arg name "$owner-development" '.runArgs += ["--name="+$name]' .devcontainer/devcontainer.json > "$run/outer-config.json"
provider+=(--override-config "$run/outer-config.json")
printf 'Development subject: workspace=%s config=%s base=.devcontainer/devcontainer.json initial=absent owner=%s\n' "$repo" "$run/outer-config.json" "$owner"
devcontainer up "${provider[@]}" "${labels[@]}" > "$run/outer-up.json" 2> "$run/outer-up.log"
outer=$(jq -er .containerId "$run/outer-up.json")
printf 'Development subject ID: %s\n' "$outer"
podman exec --workdir "$repo" "$outer" sh -c 'go version; gopls version; devcontainer --version' > "$run/container-toolchain.txt"
podman exec --workdir "$repo" "$outer" env CGO_ENABLED=0 go build -o "$run/devcorator" ./cmd/devcorator
devcontainer --version > "$run/native-cli-version.txt"
podman build --jobs=1 --memory=512m --tag "$PROFILE_IMAGE" tests/agent-features/fixture > "$run/image-build.log" 2>&1
sentinel=$(podman create --name "$owner-sentinel" "$base")
podman inspect "$sentinel" > "$run/sentinel.before"
cp tests/profiles/fixture/project/* "$run/project/.devcontainer/"
cp tests/assembled-agent/event.sh "$run/project/.devcontainer/event.sh"
cp tests/assembled-agent/assert.sh "$run/project/.devcontainer/assert.sh"
jq --arg image "$PROFILE_IMAGE" '.image=$image | .runArgs += ["--tmpfs=/tmp:rw,mode=1777,size=64m"]' \
  tests/profiles/fixture/project/devcontainer.json > "$run/project/.devcontainer/devcontainer.json"
cp -R examples/profiles/agent/.devcontainer/agent-tools examples/profiles/agent/.devcontainer/agent-dotfiles "$run/profile/"
printf 'environment=synthetic\neditor=vi\nrevision=first\n' > "$run/profile/agent-dotfiles/target.files/.config/devcorator/agent.conf"
tools=$FEATURE_REGISTRY/agent/agent-tools:1
dotfiles=$FEATURE_REGISTRY/agent/agent-dotfiles:1
# Native ordering references use the distribution identity, not a local source path.
jq --arg tools "${tools%:1}" '.installsAfter=[$tools]' "$run/profile/agent-dotfiles/devcontainer-feature.json" > "$run/changed.json"
mv "$run/changed.json" "$run/profile/agent-dotfiles/devcontainer-feature.json"
jq -n --arg tools "$tools" --arg dotfiles "$dotfiles" '{features:{($dotfiles):{},($tools):{}}}' > "$run/profile/devcontainer.json"
sha256sum "$run/project/.devcontainer/"* "$run/profile/devcontainer.json" > "$run/sources.before"

native() {
  printf '%q ' "$run/devcorator" "$@" >> "$run/native-arguments.txt"
  printf '\n' >> "$run/native-arguments.txt"
  "$run/devcorator" "$@"
}

publish() {
  local phase=$1 feature=$2
  devcontainer features package "$run/profile/$feature" --output-folder "$run/packages/$phase-$feature" > "$run/$phase-$feature-package.log" 2>&1
  devcontainer features publish "$run/profile/$feature" --registry "$FEATURE_REGISTRY" --namespace agent > "$run/$phase-$feature-publish.log" 2>&1
}

resolve() {
  local phase=$1 feature=$2 ref canonical layer digest
  ref=$FEATURE_REGISTRY/agent/$feature:1
  devcontainer features info manifest "$ref" --output-format json > "$run/$phase-$feature.json"
  canonical=$(jq -er .canonicalId "$run/$phase-$feature.json")
  layer=$(jq -er '.manifest.layers[0].digest' "$run/$phase-$feature.json")
  curl --fail --silent --show-error --cacert "$FEATURE_CA" -H 'Accept: application/vnd.oci.image.manifest.v1+json' \
    "https://$FEATURE_REGISTRY/v2/agent/$feature/manifests/1" > "$run/$phase-$feature-manifest.json"
  digest=sha256:$(sha256sum "$run/$phase-$feature-manifest.json" | cut -d' ' -f1)
  [[ "$canonical" == "$FEATURE_REGISTRY/agent/$feature@$digest" ]]
  curl --fail --silent --show-error --cacert "$FEATURE_CA" \
    "https://$FEATURE_REGISTRY/v2/agent/$feature/blobs/$layer" > "$run/$phase-$feature.tgz"
  [[ "sha256:$(sha256sum "$run/$phase-$feature.tgz" | cut -d' ' -f1)" == "$layer" ]]
  printf '%s %s manifest=%s payload=%s\n' "$phase" "$feature" "$canonical" "$layer"
}

fresh() {
  local phase=$1 version=$2 revision=$3 effective feature ref digest
  native up --workspace-folder "$run/project" --profile "$run/profile" > "$run/$phase.json" 2> "$run/$phase.log"
  [[ $(grep -c 'Resolving Feature dependencies for' "$run/$phase.log") == 2 ]]

  if grep -F 'COMMIT dev_container_feature_content_temp' "$run/$phase.log"; then
    printf 'Native build overwrote a shared Feature-content tag\n' >&2
    exit 1
  fi
  subject=$(jq -er .containerId "$run/$phase.json")
  effective=$(jq -er .effectiveWorkspace "$run/$phase.json")
  printf 'Disposable agent subject: phase=%s ID=%s effective=%s\n' "$phase" "$subject" "$effective"
  cp "$effective/.devcontainer/devcontainer-lock.json" "$run/$phase-lock.json"

  for feature in agent-tools agent-dotfiles; do
    ref=$FEATURE_REGISTRY/agent/$feature:1
    digest=$(jq -er .canonicalId "$run/$phase-$feature.json")
    jq -e --arg ref "$ref" --arg canonical "$digest" '.features[$ref].resolved == $canonical' "$run/$phase-lock.json" >/dev/null
  done

  podman inspect "$subject" > "$run/$phase-inspect.json"
  jq -e --arg workspace "$run/project" '.[0] | .Config.User == "nonroot" and any(.Mounts[]; .Source == $workspace and .Destination == $workspace)' "$run/$phase-inspect.json" >/dev/null
  podman image inspect "$(podman inspect --format '{{.Image}}' "$subject")" > "$run/$phase-image.json"
  podman history --no-trunc "$(podman inspect --format '{{.Image}}' "$subject")" > "$run/$phase-history.txt"
  podman exec --workdir "$run/project" "$subject" bash .devcontainer/assert.sh "$version" "$revision" | tee "$run/$phase-runtime.log"
}

publish fresh agent-tools
publish fresh agent-dotfiles
resolve fresh agent-tools
resolve fresh agent-dotfiles
tar -xOf "$run/fresh-agent-tools.tgz" ./release.env > "$run/published-release.env"
cmp "$run/profile/agent-tools/release.env" "$run/published-release.env"
tar -xOf "$run/fresh-agent-dotfiles.tgz" ./target.files/.config/devcorator/agent.conf > "$run/published-dotfiles.txt"
cmp "$run/profile/agent-dotfiles/target.files/.config/devcorator/agent.conf" "$run/published-dotfiles.txt"
fresh fresh 1.19.5 first
tools_line=$(grep -n -m1 'Agent tools installed:' "$run/fresh.log" | cut -d: -f1)
dotfiles_line=$(grep -n -m1 'Agent dotfiles installed:' "$run/fresh.log" | cut -d: -f1)
[[ "$tools_line" -lt "$dotfiles_line" ]]
podman exec "$subject" opencode --pure providers list > "$run/auth-omitted-process.log" 2>&1
grep -F '0 credentials' "$run/auth-omitted-process.log"
cp "$run/project/events.log" "$run/fresh.events"
podman stop "$subject" >/dev/null
native up --workspace-folder "$run/project" --profile "$run/profile" > "$run/restart.json" 2> "$run/restart.log"
[[ $(jq -er .containerId "$run/restart.json") == "$subject" && $(jq -r .reused "$run/restart.json") == true ]]
effective=$(jq -er .effectiveWorkspace "$run/restart.json")
cmp "$run/fresh-lock.json" "$effective/.devcontainer/devcontainer-lock.json"
cp "$run/project/events.log" "$run/restart.events"
devcontainer run-user-commands --workspace-folder "$effective" --config "$(jq -er .effectiveConfig "$run/restart.json")" \
  --container-id "$subject" --docker-path podman --docker-compose-path /usr/bin/false > "$run/attach.json" 2> "$run/attach.log"
cp "$run/project/events.log" "$run/attach.events"
touch "$run/project/fail-required-hook"
podman stop "$subject" >/dev/null

if native up --workspace-folder "$run/project" --profile "$run/profile" > "$run/failure.json" 2> "$run/failure.log"; then
  printf 'Required-hook failure incorrectly accepted\n' >&2
  exit 1
fi

grep -F 'Synthetic required hook failure' "$run/failure.log"
[[ ! -s "$run/failure.json" ]]
rm "$run/project/fail-required-hook"

# Updating publication must not replace or update an already selected environment.
jq '.version="1.1.0"' "$run/profile/agent-dotfiles/devcontainer-feature.json" > "$run/changed.json"
mv "$run/changed.json" "$run/profile/agent-dotfiles/devcontainer-feature.json"
printf 'environment=synthetic\neditor=vi\nrevision=second\n' > "$run/profile/agent-dotfiles/target.files/.config/devcorator/agent.conf"
publish dotfiles agent-dotfiles
resolve dotfiles agent-tools
resolve dotfiles agent-dotfiles
cmp "$run/fresh-agent-tools.json" "$run/dotfiles-agent-tools.json"
if cmp -s "$run/fresh-agent-dotfiles.json" "$run/dotfiles-agent-dotfiles.json"; then
  printf 'Dotfiles publication did not advance\n' >&2
  exit 1
fi
podman stop "$subject" >/dev/null
native up --workspace-folder "$run/project" --profile "$run/profile" > "$run/reuse-after-publish.json" 2> "$run/reuse-after-publish.log"
[[ $(jq -er .containerId "$run/reuse-after-publish.json") == "$subject" ]]
podman exec --workdir "$run/project" "$subject" bash .devcontainer/assert.sh 1.19.5 first > "$run/unchanged-runtime.log"
podman rm -f "$subject" >/dev/null
fresh dotfiles 1.19.5 second
if grep -F 'Agent tools installed:' "$run/dotfiles.log"; then
  printf 'Dotfiles-only update repeated tools installation\n' >&2
  exit 1
fi
grep -F 'Agent dotfiles installed:' "$run/dotfiles.log"

# Independent engine layer identities establish unchanged tools reuse and changed downstream content.
jq -e --slurpfile old "$run/fresh-image.json" \
  '.[0].RootFS.Layers as $new | $old[0][0].RootFS.Layers as $old | ($new|length)==($old|length) and $new[:-2]==$old[:-2] and $new[-2]!=$old[-2] and $new[-1]!=$old[-1]' \
  "$run/dotfiles-image.json" >/dev/null
podman rm -f "$subject" >/dev/null
jq '.version="1.1.0"' "$run/profile/agent-tools/devcontainer-feature.json" > "$run/changed.json"
mv "$run/changed.json" "$run/profile/agent-tools/devcontainer-feature.json"
cp tests/assembled-agent/changed-release.env "$run/profile/agent-tools/release.env"
publish tools agent-tools
resolve tools agent-tools
resolve tools agent-dotfiles
if cmp -s "$run/dotfiles-agent-tools.json" "$run/tools-agent-tools.json"; then
  printf 'Tools publication did not advance\n' >&2
  exit 1
fi
cmp "$run/dotfiles-agent-dotfiles.json" "$run/tools-agent-dotfiles.json"
fresh tools 1.19.4 second
grep -F 'Agent tools installed:' "$run/tools.log"
grep -F 'Agent dotfiles installed:' "$run/tools.log"
jq -e --slurpfile old "$run/dotfiles-image.json" \
  '.[0].RootFS.Layers as $new | $old[0][0].RootFS.Layers as $old | ($new|length)==($old|length) and $new[-4]!=$old[-4] and $new[-3]!=$old[-3] and $new[-2]!=$old[-2] and $new[-1]!=$old[-1]' \
  "$run/tools-image.json" >/dev/null
podman rm -f "$subject" >/dev/null

if native up --workspace-folder "$run/project" --profile "$run/profile" --auth-secret "$secret-missing" > "$run/missing.json" 2> "$run/missing.log"; then
  printf 'Missing named secret incorrectly accepted\n' >&2
  exit 1
fi

grep -F 'cannot access named Podman auth secret' "$run/missing.log"
[[ ! -s "$run/missing.json" ]]
(umask 077; { printf '{"synthetic":{"type":"api","key":"'; openssl rand -hex 32 | tr -d '\n'; printf '"}}'; } > "$run/dummy-auth.json")
podman secret create "$secret" "$run/dummy-auth.json" > "$run/secret-create.txt"
native up --workspace-folder "$run/project" --profile "$run/profile" --auth-secret "$secret" > "$run/auth.json" 2> "$run/auth.log"
subject=$(jq -er .containerId "$run/auth.json")
podman inspect "$subject" > "$run/auth-inspect.json"
podman exec -i "$subject" bash -c '[[ $(</home/nonroot/.local/share/opencode/auth.json) == "$(</dev/stdin)" ]]' < "$run/dummy-auth.json"
podman exec "$subject" opencode --pure providers list > "$run/auth-process.log" 2>&1
grep -F 'Synthetic' "$run/auth-process.log"
grep -F '1 credentials' "$run/auth-process.log"
podman exec "$subject" stat -c '%a %u:%g %n' /home/nonroot/.local/share/opencode/auth.json > "$run/auth-mode.txt"
[[ $(<"$run/auth-mode.txt") == '400 1000:1000 /home/nonroot/.local/share/opencode/auth.json' ]]

if podman exec "$subject" bash -c 'printf invalid > /home/nonroot/.local/share/opencode/auth.json' > "$run/auth-write.log" 2>&1; then
  printf 'Auth write unexpectedly succeeded\n' >&2
  exit 1
fi

podman exec -i "$subject" bash -c '[[ $(</home/nonroot/.local/share/opencode/auth.json) == "$(</dev/stdin)" ]]' < "$run/dummy-auth.json"
podman save --format oci-archive --output "$run/image.oci.tar" "$(podman inspect --format '{{.Image}}' "$subject")"
devcontainer features package "$run/profile" --output-folder "$run/packages/final" > "$run/package.log" 2>&1
sha256sum "$run/project/.devcontainer/"* "$run/profile/devcontainer.json" > "$run/sources.after"
cmp "$run/sources.before" "$run/sources.after"
podman exec --workdir "$repo" "$outer" env PROFILE_PROOF_DIR="$run" PROFILE_PUBLISHED_AGENT_PROOF=1 \
  go test -count=1 -v ./tests/profiles | tee "$run/observations.log"
printf 'Published agent, update/cache/tools-input, native lifecycle/auth and source safety passed\n'
