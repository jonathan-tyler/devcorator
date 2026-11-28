#!/usr/bin/env bash
# Development-lab-only checks of components and native/Feature interactions with target siblings.
set -euo pipefail

[[ -f /run/.containerenv && "$HOME" == /home/nonroot ]]
checks=("$@")

if [[ ${#checks[@]} == 0 ]]; then
  checks=(features agent-features publication overlay-profile-runtime assembled-agent runtime)
fi

for check in "${checks[@]}"; do
  case "$check" in
    features|agent-features|publication|overlay-profile-runtime|assembled-agent|runtime) ;;
    *) printf 'Unknown lab check: %s\n' "$check" >&2; exit 2 ;;
  esac
done

bash tests/container-checks.sh

mapfile -d '' scripts < <(git ls-files -z -- '*.sh' components/overlayprofiles/tests/fixtures/native-tools)

shellcheck -x "${scripts[@]}"

for script in "${scripts[@]}"; do
  bash -n "$script"
done

git diff --check
export NATIVE_CHECK_BINARY=${NATIVE_CHECK_BINARY:-${FEATURE_OUTPUT:?Registry fixture selects the output directory}/devcorator}
env CGO_ENABLED=0 go build -o "$NATIVE_CHECK_BINARY" ./cmd/devcorator

engine_check() {
  local code=0

  if [[ -f /run/dev-coordination.lock ]]; then
    exec 9< /run/dev-coordination.lock
    flock -w 60 -E 73 9 || return "$?"
  fi

  "$@" 9<&- || code=$?

  if [[ -f /run/dev-coordination.lock ]]; then
    flock -u 9 || return "$?"
    exec 9<&-
  fi

  return "$code"
}

for check in "${checks[@]}"; do
  case "$check" in
    features) engine_check bash tests/features/verify.sh ;;
    agent-features) engine_check bash tests/agent-features/verify.sh ;;
    publication) engine_check bash tests/publication/exercise.sh ;;
    overlay-profile-runtime) engine_check env OVERLAY_PROFILE_BINARY="$NATIVE_CHECK_BINARY" OVERLAY_PROFILE_PROOF_DIR="$FEATURE_OUTPUT/local-profile" bash tests/profile-runtime/exercise.sh ;;
    assembled-agent) engine_check bash tests/assembled-agent/exercise.sh ;;
    runtime) engine_check bash tests/runtime-verify.sh ;;
  esac
done
