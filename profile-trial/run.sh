#!/usr/bin/env bash
# Physical-host entry for a single checkout's manual profile trial.
set -euo pipefail
umask 077

repo=$(realpath "$(dirname "${BASH_SOURCE[0]}")/..")
root=$repo/.profile-trial
config=$repo/.devcontainer/devcontainer.json
action=${1:---help}
outcome=unrecorded
note=none
auth=()
entry=(bash)

usage() {
  printf '%s\n' \
    'Usage: bash profile-trial/run.sh try-profile DIR [--auth-secret NAME] [-- COMMAND [ARG...]]' \
    '       bash profile-trial/run.sh finish-profile [--outcome pass|fail|unrecorded]' \
    '              [--note none|tools|dotfiles|auth|startup|cleanup|other]' \
    'Exit the target shell, then finish. An omitted outcome is not a verdict.'
}

die() {
  printf '%s\n' "$*" >&2
  exit 1
}

if [[ $action == --help || ${2:-} == --help ]]; then
  usage
  exit 0
fi

shift

case "$action" in
  try-profile)
    [[ $# -gt 0 && $1 != --* ]] || die 'try-profile requires a local profile directory.'
    profile=$(realpath -e "$1")
    shift
    [[ -f $profile/devcontainer.json ]] || die 'Profile requires devcontainer.json.'

    if [[ ${1:-} == --auth-secret ]]; then
      [[ $# -ge 2 && -n $2 ]] || die '--auth-secret requires a nonempty name.'
      auth=(--auth-secret "$2")
      shift 2
    fi

    if [[ ${1:-} == -- ]]; then
      shift
      [[ $# -gt 0 ]] || die 'Supply a command after --.'
      entry=("$@")
    else
      [[ $# == 0 ]] || die 'Unexpected try-profile argument; see --help.'
    fi
    ;;
  finish-profile)
    while [[ $# -gt 0 ]]; do
      [[ $# -ge 2 ]] || die 'Finish options require values.'

      case "$1" in
        --outcome) outcome=$2 ;;
        --note) note=$2 ;;
        *) die 'Unexpected finish-profile option; see --help.' ;;
      esac

      shift 2
    done

    [[ $outcome =~ ^(pass|fail|unrecorded)$ ]] || die 'Outcome must be pass, fail or unrecorded.'
    [[ $note =~ ^(none|tools|dotfiles|auth|startup|cleanup|other)$ ]] || die 'Use a sanitized note category; see --help.'
    ;;
  *) usage >&2; exit 1 ;;
esac

[[ ! -f /run/.containerenv && ! -f /.dockerenv ]] || die 'Run the trial entry on the physical Linux/WSL host.'

for tool in podman devcontainer jq flock timeout git sha256sum; do
  command -v "$tool" >/dev/null || die "Required host tool unavailable: $tool (no tools are installed by the runner)."
done

# This is the explicitly host-scoped setup owner, not a container lifecycle script.
# shellcheck source=.devcontainer/host/setup.sh
source "$repo/.devcontainer/host/setup.sh"
engine=(podman --remote --url "$CONTAINER_HOST")

if [[ -e $root || -L $root ]]; then
  [[ -d $root && ! -L $root && $(stat -c '%u %a' "$root") == "$(id -u) 700" ]] || die 'Private session directory ownership/mode changed; refusing action.'
else
  mkdir -m 0700 "$root"
fi

[[ ! -L $root/lock ]] || die 'Session lock must not be a symlink.'
exec 9>"$root/lock"
flock -n 9 || die 'Another trial operation is active; wait for it before finish/recovery.'

state=$root/active.json

save() {
  jq "$@" "$state" > "$root/state.next"
  mv "$root/state.next" "$state"
}

field() {
  jq -er "$1" "$state"
}

lab_matches() {
  "${engine[@]}" inspect "$1" | jq -e --arg repo "$repo" --arg config "$config" \
    '.[0].Config.Labels | .["devcontainer.local_folder"] == $repo and .["devcontainer.config_file"] == $config' >/dev/null
}

load_state() {
  [[ -f $state && ! -L $state ]] || die 'No active trial. Start with try-profile DIR.'
  jq -e --arg repo "$repo" '.version == 1 and .repo == $repo and (.session | test("^trial-[a-zA-Z0-9]+$"))' "$state" >/dev/null || die 'Invalid session identity; do not replace saved state.'
  session=$root/$(field .session)
  [[ -d $session && ! -L $session ]] || die 'Saved session directory missing/changed; ownership needs diagnosis.'
  owner=$(field .session)
  project=$session/target-project
}

cleanup() {
  local ids id saved_lab initial lab_id

  load_state
  ids=$("${engine[@]}" ps -aq --no-trunc --filter "label=devcorator.manual-trial=$owner")

  if [[ $(wc -w <<< "$ids") -gt 1 ]]; then
    die 'Multiple targets claim this session; refusing ambiguous cleanup.'
  fi

  id=$(jq -r '.targetId // ""' "$state")

  if [[ -n $id && -n $ids && $id != "$ids" ]]; then
    die 'Target identity changed; refusing replacement cleanup.'
  fi

  if [[ -n $id && -z $ids ]] && "${engine[@]}" container exists "$id"; then
    die 'Saved target labels changed; refusing unowned cleanup.'
  fi

  if [[ -n $ids ]]; then
    "${engine[@]}" inspect "$ids" | jq -e --arg project "$project" \
      '.[0].Config.Labels["devcontainer.local_folder"] == $project' >/dev/null || die 'Target workspace changed; refusing cleanup.'
    "${engine[@]}" rm -f "$ids" >/dev/null
    ! "${engine[@]}" container exists "$ids" || die 'Target removal could not be verified.'
    # shellcheck disable=SC2016 # This argument is a jq expression, not shell interpolation.
    save --arg id "$ids" '.targetId = $id | .targetDisposition = "removed"'
  else
    save '.targetDisposition //= "absent on reconciliation (including partial startup)"'
  fi

  saved_lab=$(jq -r '.labId // ""' "$state")
  initial=$(field .labInitial)
  lab_id=$saved_lab

  # The create intent is durable before CLI launch, allowing recovery without its JSON result.
  if [[ -z $lab_id && $initial == absent ]]; then
    lab_id=$("${engine[@]}" ps -aq --no-trunc --filter "label=devcorator.manual-lab=$owner")
    [[ $(wc -w <<< "$lab_id") -le 1 ]] || die 'Multiple labs claim the creation intent; refusing shutdown.'
  fi

  if [[ -n $lab_id ]]; then
    "${engine[@]}" container exists "$lab_id" || die 'Saved lab is missing; diagnose before retiring this session.'
    lab_matches "$lab_id" || die 'Lab identity labels changed; refusing shutdown.'
    # shellcheck disable=SC2016 # jq owns these variables.
    save --arg id "$lab_id" '.labId = $id'

    if [[ $initial == running ]]; then
      [[ $("${engine[@]}" inspect --format '{{.State.Running}}' "$lab_id") == true ]] || die 'Borrowed lab changed state; diagnose before retiring this session.'
      save '.labDisposition = "borrowed running lab preserved"'
    else
      "${engine[@]}" stop "$lab_id" >/dev/null
      [[ $("${engine[@]}" inspect --format '{{.State.Status}}' "$lab_id") == exited ]] || die 'Lab shutdown not verified from host.'
      save '.labDisposition = "stopped and retained"'
    fi
  else
    save '.labDisposition = "absent (startup did not create a lab)"'
  fi

  save '.phase = "cleaned"'
}

if [[ $action == finish-profile ]]; then
  load_state
  [[ $(field .socket) == "$DEV_PODMAN_SOCKET" ]] || die 'Engine socket changed; select the saved socket before recovery.'
  cleanup
  # shellcheck disable=SC2016 # jq owns these variables.
  save --arg outcome "$outcome" --arg note "$note" \
    '.outcome = $outcome | .note = $note | .finished = (now | todate)'
  jq '{revision, dirty:(.dirty != ""), binarySha256, outcome, note, targetDisposition, labDisposition, sharedState:"images, caches, secrets and private local artifacts retained"}' "$state"
  mv "$state" "$session/result.json"
  exit 0
fi

[[ ! -e $state && ! -L $state ]] || die 'Unfinished/stale trial exists. Run finish-profile to reconcile it; do not replace it.'

# Lab exec also forwards stdin. Reserve the user's stream for target entry, not preparation.
exec 8<&0
exec </dev/null

printf '%s\n' \
  'WARNING: trusted profile code executes with host-engine authority.' \
  'Private profile inputs may persist in local images, caches, logs and effective state.' \
  'No home mount, publication, export, credential sync or secure erasure is provided.' \
  'Only you decide pass/fail; exiting the shell does not finish the trial.'

resource_prefix=${PROFILE_TRIAL_RESOURCE_PREFIX:-devcorator-profile}
[[ $resource_prefix =~ ^[a-z0-9][a-z0-9-]*$ ]] || die 'Resource prefix must contain lowercase letters, digits or hyphens.'
revision=$(git -C "$repo" rev-parse HEAD)
dirty=$(git -C "$repo" status --porcelain=v1 --untracked-files=all)
lab_ids=$("${engine[@]}" ps -aq --no-trunc --filter "label=devcontainer.local_folder=$repo" --filter "label=devcontainer.config_file=$config")
[[ $(wc -w <<< "$lab_ids") -le 1 ]] || die 'Multiple configured labs match this checkout; resolve ownership first.'
initial=absent

if [[ -n $lab_ids ]]; then
  initial=$("${engine[@]}" inspect --format '{{.State.Status}}' "$lab_ids")
  [[ $initial == running || $initial == exited || $initial == created ]] || die 'Configured lab has an unsupported transitional state.'
fi

session=$(mktemp -d "$root/trial-XXXXXXXX")
owner=$(basename "$session")
project=$session/target-project
image=localhost/$resource_prefix-${owner,,}:latest

jq -n --arg repo "$repo" --arg session "$owner" --arg revision "$revision" --arg dirty "$dirty" \
  --arg profile "$profile" --arg lab "$lab_ids" --arg initial "$initial" --arg config "$config" \
  --arg socket "$DEV_PODMAN_SOCKET" --arg image "$image" \
  '{version:1, repo:$repo, session:$session, revision:$revision, dirty:$dirty, profile:$profile,
    labId:$lab, labInitial:$initial, labOwner:(if $initial == "running" then "borrowed" else $session end),
    labConfig:$config, socket:$socket, image:$image, phase:"preparing", outcome:"unrecorded"}' > "$root/state.next"
mv "$root/state.next" "$state"

failed() {
  local code=$?

  trap - EXIT INT TERM HUP

  if [[ $code != 0 ]]; then
    printf 'Trial interrupted/failed; reconciling owned subjects. Details remain private in %s\n' "$session" >&2
    cleanup || printf 'Cleanup unresolved. Keep saved state and retry finish-profile after diagnosis.\n' >&2
  fi

  exit "$code"
}

trap failed EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
trap 'exit 129' HUP

provider=(--workspace-folder "$repo" --config "$config" --docker-path "$repo/.devcontainer/host/startup-podman.sh" --docker-compose-path /usr/bin/false)
labels=(--id-label "devcontainer.local_folder=$repo" --id-label "devcontainer.config_file=$config")

if [[ $initial == absent ]]; then
  labels+=(--id-label "devcorator.manual-lab=$owner")
  jq --arg name "$resource_prefix-$owner-lab" '.runArgs += ["--name="+$name]' "$config" > "$session/lab-config.json"
  provider+=(--override-config "$session/lab-config.json")
  save '.labOverrideConfig = (.repo + "/.profile-trial/" + .session + "/lab-config.json")'
fi

export DEV_PODMAN_EVENTS_SINCE
DEV_PODMAN_EVENTS_SINCE=$(date -u +%FT%TZ)
# shellcheck disable=SC2016 # jq owns these variables.
save --arg since "$DEV_PODMAN_EVENTS_SINCE" '.labStartupSince = $since'
timeout --signal=TERM --kill-after=10s 300s devcontainer up "${provider[@]}" "${labels[@]}" --log-level trace > "$session/lab-up.json" 2> "$session/lab-up.log"
lab=$(jq -er '.containerId' "$session/lab-up.json")
lab_matches "$lab" || die 'CLI lab identity mismatch.'
[[ -z $lab_ids || $lab_ids == "$lab" ]] || die 'CLI replaced the saved lab; refusing takeover.'
# shellcheck disable=SC2016 # jq owns these variables.
save --arg id "$lab" '.labId = $id'
"${engine[@]}" inspect "$lab" | jq '.[0] | {Id, Image, Mounts, User:.Config.User, Labels:.Config.Labels}' > "$session/lab-identity.json"
jq -e --arg repo "$repo" --arg socket "$DEV_PODMAN_SOCKET" \
  'any(.Mounts[]; .Source == $repo and .Destination == $repo) and any(.Mounts[]; .Source == $socket and .Destination == "/run/podman/podman.sock" and .RW == false)' \
  "$session/lab-identity.json" >/dev/null || die 'Lab workspace/socket identity mismatch.'
[[ $(devcontainer exec "${provider[@]}" --container-id "$lab" id -u) == "$DEV_UID" ]] || die 'Lab UID does not match the host workspace owner.'
[[ $(devcontainer exec "${provider[@]}" --container-id "$lab" id -g) == "$DEV_GID" ]] || die 'Lab GID does not match the host workspace owner.'
devcontainer exec "${provider[@]}" --container-id "$lab" env CGO_ENABLED=0 go build -o "$session/devcorator" ./cmd/devcorator > "$session/build.log" 2>&1
devcontainer exec "${provider[@]}" --container-id "$lab" go version -m "$session/devcorator" > "$session/binary-provenance.txt"
[[ $(git -C "$repo" rev-parse HEAD) == "$revision" && $(git -C "$repo" status --porcelain=v1 --untracked-files=all) == "$dirty" ]] || die 'Source identity changed during build; finish and retry.'
binary_hash=$(sha256sum "$session/devcorator")
# shellcheck disable=SC2016 # jq owns these variables.
save --arg hash "${binary_hash%% *}" '.binarySha256 = $hash'

# The target is a separate image-based nonroot project. Native up stages profile Features itself.
mkdir -p "$project/.devcontainer" "$session/tmp"
jq --arg image "$image" --arg owner "$owner" --arg name "$resource_prefix-$owner-target" \
  'del(.initializeCommand,.onCreateCommand,.updateContentCommand,.postCreateCommand,.postStartCommand,.postAttachCommand,.waitFor)
    | .image = $image | .runArgs[0] = ("--name="+$name)
    | .runArgs += ["--tmpfs=/tmp:rw,size=128m,mode=1777", "--label=devcorator.manual-trial="+$owner]' \
  "$repo/tests/profile-runtime/fixture/target-project/.devcontainer/devcontainer.json" > "$project/.devcontainer/devcontainer.json"
"${engine[@]}" build --jobs=1 --memory=512m --tag "$image" "$repo/tests/profile-runtime/fixture" > "$session/image-build.log" 2>&1

# Native up's CLI child needs the same real-event replay as lab startup. Scope the provider
# lookup to this native invocation; product inputs and the physical host boundary stay unchanged.
mkdir "$session/bin"
ln -s "$repo/profile-trial/podman.sh" "$session/bin/podman"
target_since=$(date -u +%FT%TZ)
# shellcheck disable=SC2016 # jq owns these variables.
save --arg since "$target_since" '.targetStartupSince = $since'

# No settings are synthesized or rewritten: native JSONC validation and precedence remain authoritative.
host_path=$PATH
PATH=$session/bin:$host_path PROFILE_TRIAL_HOST_PATH=$host_path \
  PROFILE_TRIAL_STARTUP_PROVIDER=$repo/.devcontainer/host/startup-podman.sh \
  DEV_PODMAN_EVENTS_SINCE=$target_since TMPDIR=$session/tmp \
  timeout --signal=TERM --kill-after=10s 600s "$session/devcorator" up \
  --workspace-folder "$project" --profile "$profile" "${auth[@]}" > "$session/target-up.json" 2> "$session/target-up.log"
target=$(jq -er '.containerId' "$session/target-up.json")
effective=$(jq -er '.effectiveWorkspace' "$session/target-up.json")
effective_config=$(jq -er '.effectiveConfig' "$session/target-up.json")
[[ $(jq -r '.reused' "$session/target-up.json") == false ]] || die 'A fresh target was not created.'
"${engine[@]}" inspect "$target" | jq -e --arg owner "$owner" --arg project "$project" --arg effective "$effective" --arg config "$effective_config" \
  '.[0].Config.Labels | .["devcorator.manual-trial"] == $owner and .["devcontainer.local_folder"] == $project
    and .["devcorator.effective"] == $effective and .["devcorator.effective-config"] == $config' >/dev/null || die 'Native target identity mismatch; refusing entry.'
# shellcheck disable=SC2016 # jq owns these variables.
save --arg id "$target" --arg effective "$effective" --arg config "$effective_config" \
  '.targetId = $id | .effectiveWorkspace = $effective | .effectiveConfig = $config | .phase = "ready"'
printf 'Trial ready: revision=%s dirty=%s; private identity/state=%s\n' "$revision" "$([[ -z $dirty ]] && printf no || printf yes)" "$state"
devcontainer exec --workspace-folder "$effective" --config "$effective_config" --container-id "$target" \
  --docker-path "$effective/podman-provider" --docker-compose-path /usr/bin/false "${entry[@]}" <&8
printf 'Entry exited; run finish-profile to remove the target and reconcile the lab. No verdict recorded.\n'
