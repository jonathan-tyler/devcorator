#!/usr/bin/env bash
# Lab-only check driver. The caller holds the engine/cache coordination lock.
set -euo pipefail

[[ -f /run/.containerenv && "$HOME" == /home/nonroot && $# == 4 ]] || {
  printf 'Usage in the lab: bash %s PREPARED_OUTPUT MODE EXPECTED_VERSION GROUP\n' "$0" >&2
  exit 2
}

: "${FEATURE_OUTPUT:?Supply an owned output directory}"
: "${FEATURE_OWNER:?Supply an exclusive fixture owner}"
prepared=$(realpath -e "$1")
mode=$2
expected=$3
group=$4
repo=$(pwd -P)
FEATURE_OUTPUT=$(realpath -e "$FEATURE_OUTPUT")

[[ "$prepared" == "$repo/tests/output/"* && "$FEATURE_OUTPUT" == "$repo/tests/output/"* ]]
[[ -d "$FEATURE_OUTPUT" && -O "$FEATURE_OUTPUT" && ! -e "$FEATURE_OUTPUT/verification.txt" ]]
[[ "$mode" == baseline || "$mode" == candidate ]]
[[ "$FEATURE_OWNER" =~ ^[a-z0-9][a-z0-9._-]+$ ]]

case "$group" in
  probe)
    command=(bash tests/cli-compatibility/probe.sh "$prepared/baseline/devcorator") ;;
  options)
    command=(bash tests/native-cli/options.sh) ;;
  publication)
    : "${FEATURE_SERVER_ID:?Supply the owned registry identity}"
    : "${FEATURE_VOLUME:?Supply the owned registry volume}"
    command=(bash tests/publication/exercise.sh) ;;
  local-profile)
    command=(env DEV_TEST_PUBLISH_GREETING=1 "OVERLAY_PROFILE_PROOF_DIR=$FEATURE_OUTPUT/local-profile"
      bash tests/profile-runtime/exercise.sh -test.run '^TestLocalProfileRuntime$') ;;
  assembled-profile)
    command=(bash tests/assembled-agent/exercise.sh
      -test.run '^TestPublishedAgent$/^(FreshPublicationAndReadiness|RestartAttachAndRequiredHookFailure)$') ;;
  assembled-profile-full)
    command=(bash tests/assembled-agent/exercise.sh -test.run '^TestPublishedAgent$') ;;
  profile-application)
    command=(env "OVERLAY_PROFILE_PROOF_DIR=$FEATURE_OUTPUT/profile-application"
      bash tests/profile-runtime/exercise.sh -test.run '^TestProfileApplicationRuntime$') ;;
  workspace-lifecycle)
    command=(env "LIFECYCLE_OUTPUT=$FEATURE_OUTPUT/workspace-lifecycle" "LIFECYCLE_OWNER=$FEATURE_OWNER-lifecycle"
      bash tests/workspace-lifecycle/exercise.sh) ;;
  features)
    command=(bash tests/features/verify.sh) ;;
  agent-features)
    command=(bash tests/agent-features/verify.sh) ;;
  *)
    printf 'Unknown compatibility group: %s\n' "$group" >&2
    exit 2 ;;
esac

case "$group" in
  publication|local-profile|assembled-profile|assembled-profile-full)
    : "${FEATURE_REGISTRY:?Run through with-registry.sh}"
    : "${FEATURE_CA:?Supply the fixture CA}"
    [[ -f "$FEATURE_CA" && "$NODE_EXTRA_CA_CERTS" == "$FEATURE_CA" ]] ;;
esac

revision=$(<"$prepared/revision.txt")
binary=$prepared/$mode/devcorator
pin=components/overlayprofiles/internal/core/devcontainer-cli-version.txt
ordinary=$(type -P devcontainer)
baseline=$(<"$pin")
selected=$ordinary
selected_path=$PATH

if [[ "$mode" == baseline ]]; then
  [[ "$expected" == "$baseline" ]]
else
  [[ $(jq -er '.version' "$prepared/npm-identity.json") == "$expected" && "$expected" != "$baseline" ]]
  selected=$prepared/tools/node_modules/.bin/devcontainer
  selected_path="$prepared/tools/node_modules/.bin:$PATH"
  sha256sum -c "$prepared/candidate-cli.sha256"
fi

[[ $("$ordinary" --version) == "$baseline" ]]
sha256sum -c "$prepared/baseline-cli.sha256" "$prepared/devcorator.sha256"
[[ $(git rev-parse HEAD) == "$revision" && -z $(git status --porcelain=v1 --untracked-files=all) ]]

real_podman=$(type -P podman)
tag=localhost/dev_container_feature_content_temp:latest

# Check the binding and alias set without relying on the engine's ordering.
shared_binding() {
  local code=0
  "$real_podman" image exists "$tag" || code=$?

  case "$code" in
    0) "$real_podman" image inspect "$tag" | jq -ce '.[0] | {Id, aliases: (.RepoTags | sort)}' ;;
    1) printf 'absent\n' ;;
    *) return "$code" ;;
  esac
}

shared_binding > "$FEATURE_OUTPUT/shared-tag-before.txt"
mkdir "$FEATURE_OUTPUT/engine-auth" "$FEATURE_OUTPUT/compatibility-bin"
install -m 0700 tests/cli-compatibility/scoped-podman.sh "$FEATURE_OUTPUT/compatibility-bin/podman"
: > "$FEATURE_OUTPUT/build-tag-claims.txt"

export COMPATIBILITY_PODMAN=$real_podman
export REGISTRY_AUTH_FILE=$FEATURE_OUTPUT/engine-auth/auth.json
export DEV_TEST_CLI_VERSION=$expected NATIVE_CHECK_BINARY=$binary OVERLAY_PROFILE_BINARY=$binary
export TEST_RUN_PREFIX=$FEATURE_OWNER AGENT_TEST_OWNER_PREFIX=$FEATURE_OWNER-
printf '{}\n' > "$REGISTRY_AUTH_FILE"
selection=("PATH=$FEATURE_OUTPUT/compatibility-bin:$selected_path")

[[ $(env "${selection[@]}" devcontainer --version) == "$expected" ]]
export DEV_PODMAN_EVENTS_SINCE
DEV_PODMAN_EVENTS_SINCE=$(date -u +%FT%TZ)
started=$SECONDS

{
  printf 'group=%s start=%s revision=%s mode=%s version=%s CLI=%s binary=%s lab=%s argv=' \
    "$group" "$DEV_PODMAN_EVENTS_SINCE" "$revision" "$mode" "$expected" "$selected" "$binary" "$HOSTNAME"
  printf '%q ' env "${selection[@]}" "${command[@]}"
  printf '\n'
} | tee "$FEATURE_OUTPUT/verification.txt"

exit_code=0
env "${selection[@]}" "${command[@]}" > "$FEATURE_OUTPUT/check-$group.log" 2>&1 || exit_code=$?
printf 'group=%s finish=%s elapsed=%ss exit=%s post-head=%s\n' "$group" "$(date -u +%FT%TZ)" \
  "$((SECONDS-started))" "$exit_code" "$(git rev-parse HEAD)" | tee -a "$FEATURE_OUTPUT/verification.txt"
git status --porcelain=v1 --untracked-files=all > "$FEATURE_OUTPUT/check-$group-status.txt"
[[ ! -s "$FEATURE_OUTPUT/check-$group-status.txt" && $(git rev-parse HEAD) == "$revision" ]]
shared_binding > "$FEATURE_OUTPUT/shared-tag-after.txt"
cmp "$FEATURE_OUTPUT/shared-tag-before.txt" "$FEATURE_OUTPUT/shared-tag-after.txt"
COMPATIBILITY_PODMAN="$real_podman" bash tests/cli-compatibility/scoped-podman.sh --dispose-fixture-tags
shared_binding > "$FEATURE_OUTPUT/shared-tag-final.txt"
cmp "$FEATURE_OUTPUT/shared-tag-before.txt" "$FEATURE_OUTPUT/shared-tag-final.txt"
exit "$exit_code"
