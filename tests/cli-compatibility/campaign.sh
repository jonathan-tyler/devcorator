#!/usr/bin/env bash
# Lab-only child of the HTTPS registry fixture. The caller owns engine scheduling.
set -euo pipefail

[[ -f /run/.containerenv && "$HOME" == /home/nonroot && $# == 3 ]]
: "${FEATURE_OUTPUT:?Run through with-registry.sh}"
: "${FEATURE_OWNER:?Supply an exclusive fixture owner}"
: "${FEATURE_REGISTRY:?Supply the isolated fixture registry}"
: "${FEATURE_SERVER_ID:?Supply the owned registry identity}"
prepared=$(realpath -e "$1")
mode=$2
repo=$(pwd -P)
[[ "$prepared" == "$repo/tests/output/"* && "$FEATURE_OUTPUT" == "$repo/tests/output/"* ]]
[[ "$mode" == baseline || "$mode" == candidate ]]
revision=$(<"$prepared/revision.txt")
binary=$prepared/$mode/devcorator
expected=$3
pin=components/overlayprofiles/internal/core/devcontainer-cli-version.txt
ordinary=$(type -P devcontainer)
baseline=$(<"$pin")
selected=$ordinary
selection=()

if [[ "$mode" == baseline ]]; then
  [[ "$expected" == "$baseline" ]]
else
  [[ $(jq -er '.version' "$prepared/npm-identity.json") == "$expected" && "$expected" != "$baseline" ]]
  selected=$prepared/tools/node_modules/.bin/devcontainer
  selection=("PATH=$prepared/tools/node_modules/.bin:$PATH")
  sha256sum -c "$prepared/candidate-cli.sha256"
fi

[[ $("$ordinary" --version) == "$baseline" ]]
sha256sum -c "$prepared/baseline-cli.sha256" "$prepared/devcorator.sha256"
[[ $(git rev-parse HEAD) == "$revision" && -z $(git status --porcelain=v1 --untracked-files=all) ]]

# Refuse to operate on the engine if the observed shared binding cannot be recorded.
shared_binding() {
  local tag=localhost/dev_container_feature_content_temp:latest
  local code=0

  podman image exists "$tag" || code=$?

  case "$code" in
    0) podman image inspect --format '{{.Id}} {{json .RepoTags}}' "$tag" ;;
    1) printf 'absent\n' ;;
    *) return "$code" ;;
  esac
}

shared_binding > "$FEATURE_OUTPUT/shared-tag-before.txt"
mkdir "$FEATURE_OUTPUT/engine-auth" "$FEATURE_OUTPUT/options"
export REGISTRY_AUTH_FILE=$FEATURE_OUTPUT/engine-auth/auth.json
printf '{}\n' > "$REGISTRY_AUTH_FILE"
export DEV_TEST_CLI_VERSION=$expected NATIVE_CHECK_BINARY=$binary OVERLAY_PROFILE_BINARY=$binary
printf 'mode=%s expected=%s revision=%s executable=%s\n' "$mode" "$expected" "$revision" "$binary"
[[ $(env "${selection[@]}" devcontainer --version) == "$expected" ]]
printf 'Selected CLI: %s version=%s\n' "$selected" "$expected"

result=0
run_check() {
  local name=$1 code=0 started
  shift
  started=$SECONDS

  {
    printf 'start=%s revision=%s expected=%s argv=' "$(date -u +%FT%TZ)" "$revision" "$expected"
    printf '%q ' env "${selection[@]}" "$@"
    printf '\n'
  } >> "$FEATURE_OUTPUT/verification.txt"

  env "${selection[@]}" "$@" > "$FEATURE_OUTPUT/check-$name.log" 2>&1 || code=$?
  printf '%s finish=%s elapsed=%ss exit=%s post-head=%s\n' "$name" "$(date -u +%FT%TZ)" \
    "$((SECONDS-started))" "$code" "$(git rev-parse HEAD)" | tee -a "$FEATURE_OUTPUT/verification.txt"
  git status --porcelain=v1 --untracked-files=all > "$FEATURE_OUTPUT/check-$name-status.txt"
  [[ ! -s "$FEATURE_OUTPUT/check-$name-status.txt" && $(git rev-parse HEAD) == "$revision" ]] || return 1
  shared_binding > "$FEATURE_OUTPUT/shared-tag-after-$name.txt" || return "$?"
  cmp "$FEATURE_OUTPUT/shared-tag-before.txt" "$FEATURE_OUTPUT/shared-tag-after-$name.txt" || return "$?"

  if [[ "$code" != 0 ]]; then
    result=1
  fi
}

run_check options env "FEATURE_OUTPUT=$FEATURE_OUTPUT/options" bash tests/native-cli/options.sh
run_check profile-application env "OVERLAY_PROFILE_PROOF_DIR=$FEATURE_OUTPUT/local-profile" \
  bash tests/profile-runtime/exercise.sh -test.run '^TestProfileApplicationRuntime$'
run_check workspace-lifecycle env "LIFECYCLE_OUTPUT=$FEATURE_OUTPUT/workspace-lifecycle" "LIFECYCLE_OWNER=$FEATURE_OWNER-lifecycle" \
  bash tests/workspace-lifecycle/exercise.sh
run_check features bash tests/features/verify.sh
run_check agent-features bash tests/agent-features/verify.sh
run_check publication bash tests/publication/exercise.sh
run_check local-profile env "DEV_TEST_PUBLISHED_GREETING=$FEATURE_REGISTRY/synthetic/greeting:1" \
  "OVERLAY_PROFILE_PROOF_DIR=$FEATURE_OUTPUT/local-profile" bash tests/profile-runtime/exercise.sh -test.run '^TestLocalProfileRuntime$'
run_check assembled-profile bash tests/assembled-agent/exercise.sh -test.run '^TestPublishedAgent$'
exit "$result"
