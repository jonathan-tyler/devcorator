#!/usr/bin/env bash
# Exercise native Feature layer caching from the authorized development lab.
set -euo pipefail

[[ -f /run/.containerenv && $(id -u) != 0 && $HOME == /home/nonroot ]]
[[ $(podman info --format '{{.Host.Security.Rootless}} {{.Host.Arch}}') == 'true amd64' ]]
route=$1
out=$2
lab=$3

if [[ $route != local && $route != registry ]]; then
  printf 'Unknown Feature cache route: %s\n' "$route" >&2
  exit 2
fi

fixture=$PWD/tests/delivery/fixture
base=registry.access.redhat.com/hi/core-runtime@sha256:c6126191efaf01758b5d4ef1ce35e4f5cce5fa994ca0e9168c8699d4e46d7a5f
started=$SECONDS
run=$(mktemp -d "$out/cache-$route.XXXXXX")
owner=${run##*/}
owner=${owner,,}
registry=
targets=()
tags=()
content="localhost/devcorator-feature-content-$owner:latest"
existing=$(podman images -q --filter "reference=$content")
[[ -z $existing ]]

finish() {
  local code=$?
  local target tag

  trap - EXIT

  for target in "${targets[@]}"; do
    podman rm -f "$target" >/dev/null || code=1
    ! podman container exists "$target" || code=1
  done

  if [[ -n $registry ]]; then
    podman logs "$registry" > "$run/registry.log" 2>&1 || code=1
    podman rm -fv "$registry" >/dev/null || code=1
    ! podman container exists "$registry" || code=1
  fi

  for tag in "$content" "${tags[@]}"; do
    if podman image exists "$tag"; then
      podman image untag "$tag" "$tag" || code=1
    fi
  done

  printf 'Cache %s cleanup exit=%s (test subjects and tags only; layers retained): %s\n' "$route" "$code" "$run"
  exit "$code"
}

trap finish EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

mkdir "$run/$owner" "$run/auth"
printf '{}\n' > "$run/auth/config.json"
export DOCKER_CONFIG="$run/auth" REGISTRY_AUTH_FILE="$run/auth/config.json"
unset DEVCONTAINERS_OCI_AUTH
provider=$run/$owner/podman
install -m 0700 components/overlayprofiles/internal/infrastructure/podman-provider.sh "$provider"

podman pull "$base" > "$run/base.log" 2>&1

# Confirm that the engine sees the generated fixture at the lab's own path.
printf '%s\n' "$owner" > "$run/mapping-token"
probe=$(podman create --name "$owner-mapping" --network=none --read-only --security-opt=no-new-privileges \
  --cpus=1 --memory=128m --pids-limit=64 --label "devcorator.cache=$owner" \
  --mount "type=bind,source=$run/mapping-token,target=/mapping-token,readonly" \
  --entrypoint /bin/cat "$base" /mapping-token)
targets+=("$probe")
[[ $(podman start --attach "$probe") == "$owner" ]]
printf 'Cache %s engine mapping: %s read fixture %s\n' "$route" "$probe" "$run/mapping-token"

registry_failure() {
  local operation=$1 code=$2 log=$3
  local reason='no recognized safe detail'

  # Tool logs can contain URLs, paths, or authentication details. Emit only fixed categories.
  if grep -aiFq 'connection refused' "$log" 2>/dev/null; then
    reason='connection refused'
  elif grep -aiEq 'failed to connect|connection reset' "$log" 2>/dev/null; then
    reason='connection failed'
  elif grep -aiEq 'timed out|timeout|deadline exceeded' "$log" 2>/dev/null; then
    reason='timeout'
  elif grep -aiEq 'no such host|could not resolve|temporary failure in name resolution' "$log" 2>/dev/null; then
    reason='name resolution failed'
  elif grep -aiEq 'x509:|certificate verify|certificate problem|tls handshake' "$log" 2>/dev/null; then
    reason='TLS failure'
  elif grep -aiEq 'unauthorized|authentication required|access denied|permission denied|forbidden' "$log" 2>/dev/null; then
    reason='access denied'
  elif grep -aiEq 'returned error: (401|403)' "$log" 2>/dev/null; then
    reason='HTTP access denied'
  elif grep -aiEq 'returned error: [45][0-9]{2}' "$log" 2>/dev/null; then
    reason='HTTP error response'
  elif grep -aiEq 'manifest unknown|name unknown|not found|no such (image|container)' "$log" 2>/dev/null; then
    reason='resource not found'
  elif grep -aiEq 'address already in use|no space left on device|too many requests' "$log" 2>/dev/null; then
    reason='resource unavailable'
  elif [[ $operation == readiness-response && $code == 1 ]]; then
    reason='unexpected registry response'
  fi

  printf 'Cache registry failure: operation=%s exit=%s reason=%s\n' "$operation" "$code" "$reason" >&2 || :
}

registry_step() {
  local operation=$1 log=$2 code=0
  shift 2

  "$@" 2> "$log" || code=$?

  if (( code != 0 )); then
    registry_failure "$operation" "$code" "$log"
    return "$code"
  fi
}

case "$route" in
  local)
    tools=./tools
    dotfiles=./dotfiles
    ;;
  registry)
    # Only the lab's loopback can reach this synthetic registry; it has no socket or host port.
    registry_image=registry.access.redhat.com/hi/distribution@sha256:49122e4ad65b77fd4c62207a89268cc92651dbc1c011e58aeecf0628ba63c089
    provider_url=localhost:5000
    registry_step pull "$run/registry-image.log" podman pull "$registry_image" > "$run/registry-image.stdout"
    registry=$(registry_step create "$run/registry-create.log" \
      podman create --name "$owner-registry" --label "devcorator.cache=$owner" \
      --network "container:$lab" --cpus=1 --memory=256m --pids-limit=128 \
      --security-opt=no-new-privileges -e REGISTRY_HTTP_ADDR=127.0.0.1:5000 "$registry_image")
    registry_step start "$run/registry-start.log" podman start "$registry" >/dev/null
    registry_step readiness "$run/registry-ready.log" \
      curl --noproxy '*' --fail --silent --show-error --retry 10 --retry-connrefused --max-time 5 \
      --retry-max-time 15 "http://$provider_url/v2/" > "$run/registry-ready.json"
    running=$(registry_step inspect "$run/registry-inspect.log" podman inspect --format '{{.State.Running}}' "$registry")

    if [[ $running != true ]]; then
      printf 'Cache registry failure: operation=inspect exit=1 reason=registry not running\n' >&2 || :
      exit 1
    fi

    registry_step readiness-response "$run/registry-response.log" \
      jq -e '. == {}' "$run/registry-ready.json" >/dev/null
    registry_step publish "$run/publish.log" \
      devcontainer features publish "$fixture" --registry "$provider_url" --namespace "$owner" > "$run/publish.json"
    tools=$provider_url/$owner/tools:1.0.0
    dotfiles=$provider_url/$owner/dotfiles:1.0.0

    for ref in "$tools" "$dotfiles"; do
      registry_step "manifest:${ref##*/}" "$run/${ref##*/}.log" \
        devcontainer features info manifest "$ref" --output-format json > "$run/${ref##*/}.json"
    done

    printf 'Cache registry: %s (%s), loopback=%s\n' "$registry" "$registry_image" "$provider_url"
    ;;
esac

printf 'Cache %s setup elapsed=%ss\n' "$route" "$((SECONDS-started))"

build_case() {
  local phase=$1 tool_value=$2 dot_value=$3 tools_run=$4 dotfiles_run=$5
  local start=$SECONDS
  local workspace=$run/$phase
  local config=$workspace/.devcontainer
  local tag=localhost/$owner-$phase:latest
  local id image existing code

  mkdir -p -- "$config"

  # One cold starting point per route, unchanged across its four fresh build subjects.
  printf 'FROM %s\nUSER 0\nLABEL devcorator.cache-fixture="%s"\n' "$base" "$owner" > "$config/Containerfile"

  if [[ $route == local ]]; then
    cp -R -- "$fixture/tools" "$fixture/dotfiles" "$config"
  fi

  jq -n --arg tools "$tools" --arg dotfiles "$dotfiles" --arg tool "$tool_value" --arg dot "$dot_value" \
    '{build:{dockerfile:"Containerfile",context:"."},
      overrideFeatureInstallOrder:[$tools,$dotfiles],
      features:{($tools):{value:$tool},($dotfiles):{value:$dot}}}' > "$config/devcontainer.json"

  existing=$(podman images -q --filter "reference=$tag")
  [[ -z $existing ]]
  tags+=("$tag")
  devcontainer build --workspace-folder "$workspace" --docker-path "$provider" --docker-compose-path /usr/bin/false \
    --buildkit=never --log-level trace --image-name "$tag" > "$workspace/build.json" 2> "$workspace/build.log" || {
    code=$?

    if [[ $route == registry ]]; then
      registry_failure "build:$phase" "$code" "$workspace/build.log"
    fi

    return "$code"
  }

  if [[ $route == registry ]]; then
    local ref digest

    for ref in "$tools" "$dotfiles"; do
      digest=$(jq -er '.canonicalId | split("@")[1]' "$run/${ref##*/}.json")
      jq -e --arg ref "$ref" --arg digest "$digest" '.features[$ref].integrity == $digest' \
        "$config/devcontainer-lock.json" >/dev/null
    done
  fi

  image=$(podman image inspect --format '{{.Id}}' "$tag")
  id=$(podman create --name "$owner-$phase" --network=none --read-only --security-opt=no-new-privileges \
    --cpus=1 --memory=128m --pids-limit=64 --label "devcorator.cache=$owner" --entrypoint /bin/cat "$tag" \
    /usr/local/share/cache-tools /usr/local/share/cache-dotfiles \
    /usr/local/share/cache-tools-receipt /usr/local/share/cache-dotfiles-receipt)
  targets+=("$id")
  podman start --attach "$id" > "$workspace/payload.txt"

  local -a payload

  mapfile -t payload < "$workspace/payload.txt"
  [[ ${#payload[@]} == 4 && ${payload[0]} == "$tool_value" && ${payload[1]} == "$dot_value" ]]
  [[ ${payload[2]} =~ ^[a-f0-9-]{36}$ && ${payload[3]} =~ ^[a-f0-9-]{36}$ ]]

  assert_install "$workspace/build.log" tools "$tools_run"
  assert_install "$workspace/build.log" dotfiles "$dotfiles_run"
  printf '%s %s\n' "${payload[2]}" "${payload[3]}" > "$workspace/receipts"
  printf 'Cache %s %s: elapsed=%ss image=%s subject=%s payload=%s/%s receipts=%s/%s installs=%s/%s\n' \
    "$route" "$phase" "$((SECONDS-start))" "$image" "$id" "$tool_value" "$dot_value" \
    "${payload[2]}" "${payload[3]}" "$tools_run" "$dotfiles_run"
}

assert_install() {
  local log=$1 feature=$2 expected=$3
  local seen=no

  if grep -Fq "Cache $feature installed" "$log"; then
    seen=yes
  fi

  if [[ $seen != "$expected" ]]; then
    printf 'Unexpected %s installation (expected %s, observed %s): %s\n' "$feature" "$expected" "$seen" "$log" >&2
    return 1
  fi
}

build_case initial A 1 yes yes
build_case repeat A 1 no no
build_case dotfiles A 2 no yes
build_case tools B 2 yes yes

read -r initial_tools initial_dotfiles < "$run/initial/receipts"
read -r repeat_tools repeat_dotfiles < "$run/repeat/receipts"
read -r changed_dot_tools changed_dotfiles < "$run/dotfiles/receipts"
read -r changed_tools downstream_dotfiles < "$run/tools/receipts"

[[ $repeat_tools == "$initial_tools" && $repeat_dotfiles == "$initial_dotfiles" ]]
[[ $changed_dot_tools == "$initial_tools" && $changed_dotfiles != "$initial_dotfiles" ]]
[[ $changed_tools != "$initial_tools" && $downstream_dotfiles != "$changed_dotfiles" ]]
printf 'Cache %s: fresh subject payloads, installation logs, and receipt transitions agree.\n' "$route"
