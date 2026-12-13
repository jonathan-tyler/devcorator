#!/usr/bin/env bash
# Exercise the host wrapper with isolated command outcomes inside a Dev Container.
set -euo pipefail

fake_lab=0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef

run_registry_workload() {
  # The wrapper's disposable lab lifecycle is modeled; only the workload enters the real engine.
  # shellcheck disable=SC2016 # The clean workload shell expands these variables.
  env -i PATH="${ENGINE_PATH:?}" HOME=/home/nonroot CONTAINER_HOST=unix:///run/podman/podman.sock \
    ENGINE_CLIENT="${ENGINE_CLIENT:?}" REGISTRY_CASE="$REGISTRY_CASE" \
    "$WORKLOAD_BASH" -c '
      set -euo pipefail
      cd -- "$1"

      podman() {
        if [[ $REGISTRY_CASE == registry-failure && $1 == pull &&
          $2 == registry.access.redhat.com/hi/distribution@sha256:* ]]; then
          printf "dial tcp 192.0.2.1:443: connect: connection refused; private-detail-fixture\n" >&2
          return 125
        fi

        "$ENGINE_CLIENT" "$@"
      }

      export -f podman
      exec bash tests/delivery/feature-cache.sh registry "$2" "$3"
    ' bash "$WORKLOAD_REPO" "${REGISTRY_OUTPUT:?}" "$REGISTRY_LAB"
}

fake_podman() {
  if [[ $1 == --remote ]]; then
    shift 3

    case "$1 $2" in
      'info --format') printf 'true amd64\n' ;;
      'volume create') ;;
      'volume inspect')
        local kind=build

        if [[ $3 == devcorator-go-modules ]]; then
          kind=modules
        fi

        jq -n --arg root "$CASE_DIR/$kind" --arg identity "v1:$DEV_UID:$DEV_GID:keep-id:$kind" \
          '[{Driver:"local", Scope:"local", Labels:{"devcorator.cache":$identity},
             Options:{nocopy:""}, Mountpoint:$root}]'
        ;;
      *) return 99 ;;
    esac

    return
  fi

  case "$1" in
    ps) ;;
    exec)
      [[ $2 == --user && $3 == nonroot && $4 == --workdir && $5 == "$PWD" && $6 == "$fake_lab" ]] || return 99

      if [[ -n ${REGISTRY_LAB:-} ]]; then
        run_registry_workload
        return "$?"
      fi

      printf 'synthetic workload\n'
      return "$WORKLOAD_EXIT"
      ;;
    inspect)
      [[ ${*: -1} == "$fake_lab" ]] || return 99

      case "${3:-}" in
        *devcorator.delivery*) printf '%s\n' "$(< "$CASE_DIR/owner")" ;;
        *State.Status*) printf '%s\n' "${SHUTDOWN_STATE}" ;;
        '')
          jq -n --arg repo "$PWD" --arg socket "$DEV_PODMAN_SOCKET" \
            '[{State:{Running:true}, Mounts:[{Source:$repo, Destination:$repo, RW:true},
               {Source:$socket, Destination:"/run/podman/podman.sock", RW:false}]}]'
          ;;
        *) return 99 ;;
      esac
      ;;
    stop)
      [[ $# == 2 && $2 == "$fake_lab" ]] || return 99
      printf '%s\n' "$2" >> "$CASE_DIR/stops"
      ;;
    *) return 99 ;;
  esac
}

case "${0##*/}" in
  podman) fake_podman "$@"; exit ;;
  devcontainer)
    [[ $1 == up ]]

    for arg in "$@"; do
      if [[ $arg == devcorator.delivery=* ]]; then
        printf '%s\n' "${arg#*=}" > "$CASE_DIR/owner"
      fi
    done

    printf '{"outcome":"success","containerId":"%s"}\n' "$fake_lab"
    exit
    ;;
  tee)
    "$REAL_TEE" "$@"

    if [[ ${1##*/} == workload.log ]]; then
      exit "$LOGGER_EXIT"
    fi

    exit
    ;;
esac

[[ -S /run/podman/podman.sock && -f /run/.containerenv && $(id -u) != 0 ]]
source_file=$(realpath -- "${BASH_SOURCE[0]}")
repo=$(dirname -- "$(dirname -- "$(dirname -- "$source_file")")")
bash_path=$(type -P bash)
tee_path=$(type -P tee)
engine_path=$PATH
engine_client=$(type -P podman)
registry_lab=
registry_output=

if [[ $# == 2 && $1 == registry && $2 =~ ^[a-f0-9]{64}$ ]]; then
  registry_lab=$2
  [[ $("$engine_client" inspect --format '{{.State.Status}}' "$registry_lab") == running ]]
  [[ $("$engine_client" exec "$registry_lab" readlink /proc/self/ns/net) == "$(readlink /proc/self/ns/net)" ]]
  mkdir -p -- "$repo/tests/output"
  registry_output=$(mktemp -d "$repo/tests/output/registry-wrapper.XXXXXX")
elif [[ $# != 0 ]]; then
  printf 'Usage: %s [registry RUNNING_LAB_ID]\n' "$0" >&2
  exit 2
fi

scratch=$(mktemp -d)

cleanup() {
  find "$scratch" \( -type f -o -type l \) -delete
  find "$scratch" -depth -type d -exec rmdir -- {} +
}

trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

mkdir -p "$scratch/bin" "$scratch/repo/.devcontainer/host"
cp -- "$repo"/.devcontainer/host/{verify-delivery,setup,go-caches}.sh "$scratch/repo/.devcontainer/host/"

for tool in bash chmod date dirname env find flock id jq mkdir mktemp realpath rm stat timeout uname; do
  ln -s -- "$(type -P "$tool")" "$scratch/bin/$tool"
done

for tool in devcontainer podman tee; do
  ln -s -- "$scratch/fakes.sh" "$scratch/bin/$tool"
done

install -m 700 -- "$source_file" "$scratch/fakes.sh"

run_case() {
  local name=$1 workload=$2 logger=$3 state=$4 expected=$5 marker=$6 diagnostics=${7:-open}
  local receipt=$scratch/$name run_name=delivery.$name actual=0 result=0
  local case_output=

  mkdir -p "$receipt"/{modules,build}
  : > "$receipt/github-output"

  if [[ -n $registry_lab ]]; then
    case_output=$registry_output/$name
    mkdir -- "$case_output" || return "$?"
  fi

  # Setup may stat the bind's socket inode, but only the isolated fake client can resolve.
  # shellcheck disable=SC2016 # The child shell expands these variables with its clean PATH.
  env -i PATH="$scratch/bin" CASE_DIR="$receipt" REAL_TEE="$tee_path" \
    DEV_PODMAN_SOCKET=/run/podman/podman.sock GITHUB_OUTPUT="$receipt/github-output" \
    WORKLOAD_EXIT="$workload" LOGGER_EXIT="$logger" SHUTDOWN_STATE="$state" \
    REGISTRY_LAB="$registry_lab" REGISTRY_CASE="$name" REGISTRY_OUTPUT="$case_output" \
    ENGINE_PATH="$engine_path" ENGINE_CLIENT="$engine_client" WORKLOAD_REPO="$repo" WORKLOAD_BASH="$bash_path" \
    "$bash_path" -c '
      for tool in devcontainer podman tee; do
        [[ $(command -v "$tool") == "$PATH/$tool" ]] || exit 99
      done

      if [[ $1 == closed ]]; then
        exec 2>&-
      fi

      shift
      exec bash "$@"
    ' bash "$diagnostics" "$scratch/repo/.devcontainer/host/verify-delivery.sh" "${fake_lab:0:40}" "$run_name" \
    > "$receipt/transcript" 2>&1 || actual=$?

  printf '\n%s: workload=%s logger=%s shutdown=%s exit=%s expected=%s marker=%q\n' \
    "$name" "$workload" "$logger" "$state" "$actual" "$expected" "$(< "$receipt/github-output")"
  cat -- "$receipt/transcript" || return "$?"

  [[ $actual == "$expected" && $(< "$receipt/github-output") == "$marker" ]] || result=1
  if [[ -s $receipt/stops ]] && ! grep -Fxqv "$fake_lab" "$receipt/stops"; then
    printf 'Stops targeted only %s\n' "$fake_lab"
  else
    result=1
  fi

  if [[ -n $registry_lab ]]; then
    assert_registry_case "$name" "$case_output" "$receipt/transcript" \
      "$scratch/repo/tests/output/$run_name/workload.log" || return 1
    return "$result"
  fi

  grep -Fq 'synthetic workload' "$scratch/repo/tests/output/$run_name/workload.log" || result=1

  if [[ $diagnostics == open ]] && (( workload != 0 )); then
    grep -Eiq "workload.*(exit|status).*${workload}" "$receipt/transcript" || result=1
  fi

  if [[ $diagnostics == open ]] && (( logger != 0 )); then
    grep -Eiq "(log|tee).*(exit|status).*${logger}" "$receipt/transcript" || result=1
  fi

  if [[ $state != exited ]]; then
    grep -Fq 'shutdown unverified' "$receipt/transcript" || result=1
  fi

  return "$result"
}

assert_registry_case() {
  local name=$1 output=$2 transcript=$3 workload_log=$4
  local -a runs=("$output"/cache-registry.*)

  [[ ${#runs[@]} == 1 && -d ${runs[0]} ]] || return 1

  local owner=${runs[0]##*/} subjects tag images
  owner=${owner,,}

  subjects=$("$engine_client" ps -aq --filter "label=devcorator.cache=$owner") || return "$?"
  [[ -z $subjects ]] || return 1

  for tag in "localhost/devcorator-feature-content-$owner:latest" \
    "localhost/$owner-"{initial,repeat,dotfiles,tools}:latest; do
    images=$("$engine_client" images -q --filter "reference=$tag") || return "$?"
    [[ -z $images ]] || return 1
  done

  printf 'Real cache subjects and tags absent: owner=%s\n' "$owner"

  if [[ $name == registry-failure ]]; then
    local log

    grep -Fq 'private-detail-fixture' "${runs[0]}/registry-image.log" || return 1

    for log in "$transcript" "$workload_log"; do
      grep -Ei 'operation=pull([[:space:]]|$)' "$log" | grep -Fi 'connection refused' || return 1
      ! grep -Fq 'private-detail-fixture' "$log" || return 1
    done
  else
    [[ -s ${runs[0]}/tools/receipts ]] || return 1
  fi
}

failed=0

if [[ -n $registry_lab ]]; then
  run_case registry-failure 125 0 exited 125 '' || failed=1
  run_case registry-success 0 0 exited 0 verified=true || failed=1
  exit "$failed"
fi

run_case success 0 0 exited 0 verified=true || failed=1
run_case workload 37 0 exited 37 '' || failed=1
run_case logger 0 74 exited 74 '' || failed=1
run_case both 37 74 exited 37 '' || failed=1
run_case shutdown 0 0 running 1 '' || failed=1
run_case workload-no-stderr 37 0 exited 37 '' closed || failed=1
run_case logger-no-stderr 0 74 exited 74 '' closed || failed=1
run_case both-no-stderr 37 74 exited 37 '' closed || failed=1

cleanup
trap - EXIT

exit "$failed"
