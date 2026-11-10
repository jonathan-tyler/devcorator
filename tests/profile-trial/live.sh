#!/usr/bin/env bash
# Run on the physical host with the caller's exclusive heavy-run slot held.
set -euo pipefail
umask 077

repo=$(realpath "$(dirname "${BASH_SOURCE[0]}")/../..")
cd "$repo"
# shellcheck source=.devcontainer/host/setup.sh
source .devcontainer/host/setup.sh
mkdir -p tests/output
run=$(mktemp -d "$repo/tests/output/${TEST_RUN_PREFIX:-devcorator}-manual.XXXXXX")
export PROFILE_TRIAL_RESOURCE_PREFIX=${TEST_RUN_PREFIX:-devcorator-manual}
export XDG_CONFIG_HOME=$run/settings
export REGISTRY_AUTH_FILE=$run/registry-auth.json
export DOCKER_CONFIG=$run/docker

mkdir -p "$XDG_CONFIG_HOME" "$DOCKER_CONFIG"
printf '{}\n' > "$REGISTRY_AUTH_FILE"
[[ ! -e .profile-trial/active.json ]]
free -h
df -h "$repo"
podman stats --no-stream

profile=$repo/examples/profiles/agent/.devcontainer
runner=$repo/profile-trial/run.sh
state=$repo/.profile-trial/active.json
active_pid=
borrowed_started=false
sentinel=
secret=
lab=

finish() {
  local code=$?

  trap - EXIT

  if [[ -n $active_pid ]]; then
    kill -TERM -- "-$active_pid" 2>/dev/null || true
    wait "$active_pid" || true
  fi

  if [[ -f $state ]]; then
    bash "$runner" finish-profile > "$run/failure-cleanup.json" || code=1
  fi

  if [[ $borrowed_started == true ]]; then
    podman stop "$lab" >/dev/null || code=1
    [[ $(podman inspect --format '{{.State.Status}}' "$lab") == exited ]] || code=1
  fi

  if [[ -n $sentinel ]]; then
    podman rm -f "$sentinel" >/dev/null || code=1
  fi

  if [[ -n $secret ]]; then
    podman secret rm "$secret" >/dev/null || code=1
  fi

  printf 'Manual profile checks output: %s (exit %s)\n' "$run" "$code"
  exit "$code"
}

trap finish EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

git ls-files -z examples/profiles/agent | xargs -0 sha256sum > "$run/sources.before"
bash "$runner" try-profile "$profile" -- bash < tests/profile-trial/inside.sh > "$run/fresh.log" 2>&1
grep -Fx 'Synthetic target entry, tools, dotfiles and writable tmp passed' "$run/fresh.log"
cp "$state" "$run/fresh-state.json"
lab=$(jq -er .labId "$state")
target=$(jq -er .targetId "$state")
[[ $(jq -r .labInitial "$state") =~ ^(absent|exited)$ ]]

if bash "$runner" try-profile "$profile" -- true > "$run/collision.log" 2>&1; then
  printf 'Unfinished trial was silently replaced\n' >&2
  exit 1
fi

just devcontainer finish-profile pass tools > "$run/finish.json"
jq -e '.outcome == "pass" and .note == "tools" and .labDisposition == "stopped and retained"' "$run/finish.json"
if podman container exists "$target"; then
  printf 'Disposable target survived finish\n' >&2
  exit 1
fi
[[ $(podman inspect --format '{{.State.Status}}' "$lab") == exited ]]
git ls-files -z examples/profiles/agent | xargs -0 sha256sum > "$run/sources.after"
cmp "$run/sources.before" "$run/sources.after"

# A completed entry with no finish simulates a later process recovering persisted state.
just devcontainer try-profile "$profile" < tests/profile-trial/inside.sh > "$run/recovery.log" 2>&1
grep -Fx 'Synthetic target entry, tools, dotfiles and writable tmp passed' "$run/recovery.log"
cp "$state" "$run/recovery-state.json"
[[ $(jq -r .labInitial "$state") == exited ]]
bash "$runner" finish-profile --outcome fail --note dotfiles > "$run/recovered.json"
jq -e '.outcome == "fail" and .note == "dotfiles"' "$run/recovered.json"
[[ $(podman inspect --format '{{.State.Status}}' "$lab") == exited ]]

# A failed entry happens after target creation; normal error cleanup must reconcile both IDs.
if bash "$runner" try-profile "$profile" -- false > "$run/partial-failure.log" 2>&1; then
  printf 'Failed target entry reported success\n' >&2
  exit 1
fi

cp "$state" "$run/partial-state.json"
[[ $(jq -r .phase "$state") == cleaned ]]
target=$(jq -er .targetId "$state")
[[ $(podman inspect --format '{{.State.Status}}' "$lab") == exited ]]

if podman container exists "$target"; then
  printf 'Partial-failure target survived cleanup\n' >&2
  exit 1
fi

bash "$runner" finish-profile > "$run/partial-finish.json"
jq -e '.outcome == "unrecorded"' "$run/partial-finish.json"

wait_ready() {
  local attempt

  for ((attempt=0; attempt<180; attempt++)); do
    if [[ -f $state ]] && jq -e '.phase == "ready"' "$state" >/dev/null; then
      return
    fi

    kill -0 "$active_pid" || return 1
    sleep 1
  done

  printf 'Target did not become ready within the test bound\n' >&2
  return 1
}

setsid bash "$runner" try-profile "$profile" -- sleep 300 > "$run/interrupt.log" 2>&1 &
active_pid=$!
wait_ready
cp "$state" "$run/interrupt-state.json"
target=$(jq -er .targetId "$state")
kill -TERM -- "-$active_pid"

if wait "$active_pid"; then
  printf 'TERM interruption reported success\n' >&2
  exit 1
fi

active_pid=
[[ $(jq -r .phase "$state") == cleaned ]]
[[ $(podman inspect --format '{{.State.Status}}' "$lab") == exited ]]

if podman container exists "$target"; then
  printf 'Interrupted target survived cleanup\n' >&2
  exit 1
fi

bash "$runner" finish-profile > "$run/interrupt-finish.json"
jq -e '.outcome == "unrecorded"' "$run/interrupt-finish.json"

# SIGKILL bypasses traps; a new process must reconcile the saved creation intent and exact IDs.
setsid bash "$runner" try-profile "$profile" -- sleep 300 > "$run/crash.log" 2>&1 &
active_pid=$!
wait_ready
cp "$state" "$run/crash-state.json"
target=$(jq -er .targetId "$state")
kill -KILL -- "-$active_pid"
wait "$active_pid" || true
active_pid=
bash "$runner" finish-profile > "$run/crash-finish.json"
[[ $(podman inspect --format '{{.State.Status}}' "$lab") == exited ]]

if podman container exists "$target"; then
  printf 'Crash-recovered target survived cleanup\n' >&2
  exit 1
fi

# Colliding ownership labels must not grant permission to choose either subject.
bash "$runner" try-profile "$profile" -- true > "$run/ownership.log" 2>&1
owner=$(jq -er .session "$state")
target=$(jq -er .targetId "$state")
project=$repo/.profile-trial/$owner/target-project
image=$(jq -er .image "$state")
sentinel=$(podman run -d --name "${TEST_RUN_PREFIX:-devcorator}-ownership-$(basename "$run")" \
  --label "devcorator.manual-trial=$owner" --label "devcontainer.local_folder=$project" \
  --cpus=0.5 --memory=128m --pids-limit=64 "$image")

if bash "$runner" finish-profile > "$run/ownership-refusal.log" 2>&1; then
  printf 'Ambiguous target ownership was accepted\n' >&2
  exit 1
fi

[[ $(podman inspect --format '{{.State.Status}}' "$sentinel") == running ]]
[[ $(podman inspect --format '{{.State.Status}}' "$target") == running ]]
podman rm -f "$sentinel" >/dev/null
sentinel=
bash "$runner" finish-profile > "$run/ownership-finish.json"

# The verifier now owns starting/shutting down the lab, while the runner only borrows it.
printf 'Borrowed-lab setup: id=%s initial=exited owner=live-verifier final=stopped-retained\n' "$lab"
borrowed_started=true
podman start "$lab" >/dev/null
image=$(jq -er .image "$run/fresh-state.json")
sentinel=$(podman run -d --name "${TEST_RUN_PREFIX:-devcorator}-manual-sentinel-$(basename "$run")" \
  --cpus=0.5 --memory=128m --pids-limit=64 "$image")
secret=${TEST_RUN_PREFIX:-devcorator}-dummy-$(basename "$run" | tr '[:upper:]' '[:lower:]')
jq -n --arg key "$(openssl rand -hex 32)" '{synthetic:{type:"api",key:$key}}' | podman secret create "$secret" - >/dev/null
mkdir -p "$XDG_CONFIG_HOME/devcorator"
jq -n --arg name "$secret" '{authSecret:$name}' > "$XDG_CONFIG_HOME/devcorator/config.jsonc"
bash "$runner" try-profile "$profile" -- bash < tests/profile-trial/inside-auth.sh > "$run/auth-configured.log" 2>&1
grep -Fx 'Synthetic runtime auth is readable and read-only' "$run/auth-configured.log"
cp "$state" "$run/borrowed-state.json"
[[ $(jq -r .labInitial "$state") == running ]]
bash "$runner" finish-profile > "$run/borrowed-finish.json"
jq -e '.labDisposition == "borrowed running lab preserved" and .outcome == "unrecorded"' "$run/borrowed-finish.json"
[[ $(podman inspect --format '{{.State.Status}}' "$lab") == running ]]
[[ $(podman inspect --format '{{.State.Status}}' "$sentinel") == running ]]
podman secret inspect "$secret" >/dev/null
podman image exists "$image"

# The configured missing selection must be overridden by an explicit existing dummy name.
jq -n --arg name "$secret-missing" '{authSecret:$name}' > "$XDG_CONFIG_HOME/devcorator/config.jsonc"
bash "$runner" try-profile "$profile" --auth-secret "$secret" -- bash < tests/profile-trial/inside-auth.sh > "$run/auth-override.log" 2>&1
grep -Fx 'Synthetic runtime auth is readable and read-only' "$run/auth-override.log"
bash "$runner" finish-profile > "$run/override-finish.json"
[[ $(podman inspect --format '{{.State.Status}}' "$lab") == running ]]
[[ $(podman inspect --format '{{.State.Status}}' "$sentinel") == running ]]
git ls-files -z examples/profiles/agent | xargs -0 sha256sum > "$run/sources.final"
cmp "$run/sources.before" "$run/sources.final"
printf 'Fresh/finish/partial/interruption/crash, source preservation, borrowed/sentinel/shared retention and synthetic auth checks passed\n'
