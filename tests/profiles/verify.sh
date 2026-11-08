#!/usr/bin/env bash
# Host-only: exercise the native process through the installed CLI and rootless Podman.
set -euo pipefail

repo=$(realpath "$(dirname "${BASH_SOURCE[0]}")/../..")
cd "$repo"
binary=${PROFILE_BINARY:?Build the native process with container Go first}
run=${PROFILE_PROOF_DIR:?Select a unique repository tests/output directory}
run=$(realpath "$run")

case "$run" in
  "$repo"/tests/output/*) ;;
  *) printf 'Profile proof must use a uniquely owned tests/output directory\n' >&2; exit 1 ;;
esac

prefix=${PROFILE_TEST_PREFIX:-devcorator-profile}
owner=$prefix-$(basename "$run")
mkdir "$run/project" "$run/project/.devcontainer" "$run/profile" "$run/tmp" "$run/docker-config"
printf '{}\n' > "$run/registry-auth.json"
export DOCKER_CONFIG="$run/docker-config"
export REGISTRY_AUTH_FILE="$run/registry-auth.json"
cp tests/profiles/fixture/project/* "$run/project/.devcontainer/"
cp -R tests/profiles/fixture/profile/. "$run/profile/"
export PROFILE_IMAGE="localhost/devcorator-profile:$owner"
export PROFILE_SUBJECT_NAME="$owner-subject"
export TMPDIR="$run/tmp"
subject=
sentinel=
secret=$owner-auth
effective=

native() {
  printf '%q ' "$binary" "$@" >> "$run/native-arguments.txt"
  printf '\n' >> "$run/native-arguments.txt"
  "$binary" "$@"
}

finish() {
  local code=$?
  trap - EXIT
  local id

  for id in $(podman ps -aq --filter "label=devcorator.profile=$run/profile"); do
    podman stop "$id" >/dev/null || code=1
    [[ $(podman inspect --format '{{.State.Status}}' "$id") == exited ]] || code=1
    printf 'Disposable profile subject %s stopped; removing owned fixture container\n' "$id"
    podman rm "$id" >/dev/null || code=1
  done

  if [[ -n "$sentinel" ]]; then
    [[ $(podman inspect --format '{{.State.Status}}' "$sentinel") == created ]] || code=1
    podman inspect "$sentinel" > "$run/sentinel.after"
    cmp "$run/sentinel.before" "$run/sentinel.after" || code=1
    podman image exists "$base" || code=1
    podman rm "$sentinel" >/dev/null || code=1
  fi

  if podman secret exists "$secret"; then
    podman secret rm "$secret" >/dev/null || code=1
  fi

  rm -f "$run/dummy-auth.json"

  # Only this invocation's synthetic source/effective trees; remove files then empty directories.
  for directory in "$run/project" "$run/profile" "$run/tmp" "$run/packages"; do
    if [[ -d "$directory" ]]; then
      find "$directory" -type f -delete || code=1
      find "$directory" -type l -delete || code=1
      find "$directory" -depth -type d -exec rmdir -- '{}' \; || code=1
    fi
  done

  if podman image exists "$PROFILE_IMAGE"; then
    podman image untag "$PROFILE_IMAGE" || code=1
  fi

  printf 'Profile output=%s cleanup-exit=%s; dummy secret removed; shared base/cache retained\n' "$run" "$code"
  exit "$code"
}

trap finish EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
base=registry.access.redhat.com/hi/core-runtime@sha256:c6126191efaf01758b5d4ef1ce35e4f5cce5fa994ca0e9168c8699d4e46d7a5f
devcontainer --version > "$run/cli-version.txt"
podman version > "$run/engine-version.txt"
podman manifest inspect registry.access.redhat.com/hi/core-runtime:2.43-builder > "$run/base-manifest.json"
jq -e '.manifests[] | select(.platform.os == "linux" and .platform.architecture == "amd64" and .digest == "sha256:c6126191efaf01758b5d4ef1ce35e4f5cce5fa994ca0e9168c8699d4e46d7a5f")' "$run/base-manifest.json" >/dev/null
podman build --jobs=1 --memory=512m --tag "$PROFILE_IMAGE" tests/profiles/fixture > "$run/image-build.log" 2>&1
podman image inspect "$PROFILE_IMAGE" > "$run/project-image.json"
opencode_binary=$(realpath "$(command -v opencode)")
opencode --version > "$run/opencode-version.txt"
sha256sum "$opencode_binary" > "$run/opencode-binary.sha256"
jq --arg image "$PROFILE_IMAGE" --arg opencode "$opencode_binary" \
  '.image=$image | .mounts=["source="+$opencode+",target=/usr/local/bin/opencode,type=bind,readonly"]' \
  tests/profiles/fixture/project/devcontainer.json > "$run/project/.devcontainer/devcontainer.json"
sentinel=$(podman create --name "$owner-sentinel" "$base")
podman inspect "$sentinel" > "$run/sentinel.before"
printf 'Profile subject initial=absent workspace=%s config=.devcontainer/devcontainer.json owner=%s\n' "$run/project" "$owner"
sources=("$run/project/.devcontainer/"* "$run/profile/devcontainer.json" "$run/profile/proof/"*)
sha256sum "${sources[@]}" > "$run/sources.before"

if CONTAINER_HOST="unix://$run/absent.sock" native up --workspace-folder "$run/project" --profile "$run/profile" > "$run/engine-missing.json" 2> "$run/engine-missing.log"; then
  printf 'Unavailable engine incorrectly accepted\n' >&2
  exit 1
fi

grep -F 'accessible rootless linux/amd64 Podman engine' "$run/engine-missing.log"
[[ ! -s "$run/engine-missing.json" ]]

native up --workspace-folder "$run/project" --profile "$run/profile" > "$run/fresh.json" 2> "$run/fresh.log"
subject=$(jq -er .containerId "$run/fresh.json")
effective=$(jq -er .effectiveWorkspace "$run/fresh.json")
cp "$effective/.devcontainer/devcontainer-lock.json" "$run/effective-lock.json"
jq -e '.features["ghcr.io/devcontainers/feature-starter/hello:1.0.2"].resolved == "ghcr.io/devcontainers/feature-starter/hello@sha256:ab618d6e7c3f5e12e722b5cecbc2fe537fa18675c5c08963ea6cfbc1a0f0b74b"' "$run/effective-lock.json" >/dev/null
printf 'Profile subject ID=%s effective=%s\n' "$subject" "$effective"
[[ $(jq -r .workspaceFolder "$run/fresh.json") == "$run/project" ]]
podman inspect "$subject" > "$run/fresh-inspect.json"
jq -e --arg workspace "$run/project" '.[0] | .Config.User == "nonroot" and any(.Mounts[]; .Source == $workspace and .Destination == $workspace)' "$run/fresh-inspect.json" >/dev/null
podman exec "$subject" bash -c '[[ ! -e /home/nonroot/.local/share/opencode/auth.json ]]'
podman exec "$subject" opencode --pure providers list > "$run/auth-omitted-process.log" 2>&1
grep -F '0 credentials' "$run/auth-omitted-process.log"
cp "$run/project/events.log" "$run/fresh.events"
podman stop "$subject" >/dev/null
native up --workspace-folder "$run/project" --profile "$run/profile" > "$run/restart.json" 2> "$run/restart.log"
[[ $(jq -er .containerId "$run/restart.json") == "$subject" && $(jq -r .reused "$run/restart.json") == true ]]
cmp "$run/effective-lock.json" "$effective/.devcontainer/devcontainer-lock.json"
cp "$run/project/events.log" "$run/restart.events"
config=$(jq -er .effectiveConfig "$run/restart.json")
devcontainer run-user-commands --workspace-folder "$effective" --config "$config" --container-id "$subject" \
  --docker-path podman --docker-compose-path /usr/bin/false > "$run/attach.json" 2> "$run/attach.log"
cp "$run/project/events.log" "$run/attach.events"

touch "$run/project/fail-required-hook"
podman stop "$subject" >/dev/null

if native up --workspace-folder "$run/project" --profile "$run/profile" > "$run/failure.json" 2> "$run/failure.log"; then
  printf 'Required-hook failure incorrectly reported success\n' >&2
  exit 1
fi

grep -F 'Synthetic required hook failure' "$run/failure.log"
[[ ! -s "$run/failure.json" ]]
rm "$run/project/fail-required-hook"
podman stop "$subject" >/dev/null
podman rm "$subject" >/dev/null

if native up --workspace-folder "$run/project" --profile "$run/profile" --auth-secret "$secret-missing" > "$run/missing.json" 2> "$run/missing.log"; then
  printf 'Missing named secret incorrectly accepted\n' >&2
  exit 1
fi

grep -F 'cannot access named Podman auth secret' "$run/missing.log"
[[ ! -s "$run/missing.json" ]]
# Generated dummy material goes only to a mode-0600 test file and secret-create stdin.
(umask 077; { printf '{"synthetic":{"type":"api","key":"'; openssl rand -hex 32 | tr -d '\n'; printf '"}}'; } > "$run/dummy-auth.json")
podman secret create "$secret" "$run/dummy-auth.json" > "$run/secret-create.txt"
PROFILE_SUBJECT_NAME="$owner-auth-subject" native up --workspace-folder "$run/project" --profile "$run/profile" --auth-secret "$secret" > "$run/auth.json" 2> "$run/auth.log"
subject=$(jq -er .containerId "$run/auth.json")
podman inspect "$subject" > "$run/auth-inspect.json"
podman exec -i "$subject" bash -c '[[ $(</home/nonroot/.local/share/opencode/auth.json) == "$(</dev/stdin)" ]]' < "$run/dummy-auth.json"
podman exec "$subject" opencode --pure providers list > "$run/auth-process.log" 2>&1
grep -F 'Synthetic' "$run/auth-process.log"
grep -F '1 credentials' "$run/auth-process.log"
podman exec "$subject" stat -c '%a %u:%g %n' /home/nonroot/.local/share/opencode/auth.json > "$run/auth-mode.txt"
[[ $(<"$run/auth-mode.txt") == '400 1000:1000 /home/nonroot/.local/share/opencode/auth.json' ]]

if podman exec "$subject" bash -c 'printf invalid > /home/nonroot/.local/share/opencode/auth.json' > "$run/auth-write.log" 2>&1; then
  printf 'Auth write incorrectly succeeded\n' >&2
  exit 1
fi

podman exec -i "$subject" bash -c '[[ $(</home/nonroot/.local/share/opencode/auth.json) == "$(</dev/stdin)" ]]' < "$run/dummy-auth.json"
podman save --format oci-archive --output "$run/image.oci.tar" "$(podman inspect --format '{{.Image}}' "$subject")"
devcontainer features package "$run/profile" --output-folder "$run/packages" > "$run/package.log" 2>&1
sha256sum "${sources[@]}" > "$run/sources.after"
cmp "$run/sources.before" "$run/sources.after"
podman exec --workdir "$repo" "${PROFILE_GO_SUBJECT:?Select the exclusively owned Go development subject}" \
  env PROFILE_PROOF_DIR="$run" go test -count=1 -v ./tests/profiles | tee "$run/observations.log"
printf 'Native up/create/restart/explicit-attach/required-failure/omission/missing-secret/read-only auth/source preservation passed\n'
