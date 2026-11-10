#!/usr/bin/env bash
# Fail-fast, clean-revision verification. The caller owns any external resource slot.
set -euo pipefail

repo=$(realpath "$(dirname "${BASH_SOURCE[0]}")/../..")
base=${1:?Supply the full base revision}
result=${2:?Supply the full result revision}

cd "$repo"
[[ $base =~ ^[a-f0-9]{40}$ && $result =~ ^[a-f0-9]{40}$ ]]
git merge-base --is-ancestor "$base" "$result"

assert_result() {
  [[ $(git rev-parse HEAD) == "$result" ]]
  [[ -z $(git status --porcelain=v1 --untracked-files=all) ]]
}

assert_result
mkdir -p tests/output
run=$(mktemp -d "$repo/tests/output/${TEST_RUN_PREFIX:-devcorator}-exact.XXXXXX")

check() {
  local code=0 started finished
  started=$(date -u +%FT%TZ)

  printf 'CHECK start=%s command=' "$started"
  printf '%q ' "$@"
  printf '\n'
  "$@" || code=$?
  finished=$(date -u +%FT%TZ)
  printf 'CHECK finish=%s exit=%s revision=%s\n' "$finished" "$code" "$(git rev-parse HEAD)"
  assert_result
  return "$code"
}

printf 'Exact verification: base=%s result=%s start=%s worktree=clean output=%s\n' "$base" "$result" "$(date -u +%FT%TZ)" "$run"
check bash tests/profile-trial/public.sh
check shellcheck -x profile-trial/run.sh profile-trial/podman.sh tests/profile-trial/inside.sh tests/profile-trial/inside-auth.sh \
  tests/profile-trial/live.sh tests/profile-trial/public.sh tests/profile-trial/verify-result.sh

for script in profile-trial/*.sh tests/profile-trial/*.sh; do
  check bash -n "$script"
done

check git diff --check "$base...$result" --
check bash tests/host/verify.sh

# Use a fresh exact-result checkout to prove absent -> created, not an old retained lab's restart.
check git clone --quiet --no-hardlinks "$repo" "$run/checkout"
[[ $(git -C "$run/checkout" rev-parse HEAD) == "$result" ]]
check bash "$run/checkout/tests/profile-trial/live.sh"
assert_result
printf 'Exact verification passed: result=%s finish=%s worktree=clean\n' "$result" "$(date -u +%FT%TZ)"
