#!/usr/bin/env bash
# Lab-only: exercise the CLI and binary selected by the comparison driver.
set -euo pipefail

[[ -f /run/.containerenv && $(id -u) != 0 && $HOME == /home/nonroot && $# == 1 ]]
: "${FEATURE_OUTPUT:?Run through the compatibility driver}"
: "${NATIVE_CHECK_BINARY:?Supply the selected Devcorator binary}"
: "${DEV_TEST_CLI_VERSION:?Supply the independently selected CLI version}"
pin=components/overlayprofiles/internal/core/devcontainer-cli-version.txt
ordinary=$1
native=$(type -P devcontainer)
version=$("$native" --version)
[[ "$version" == "$DEV_TEST_CLI_VERSION" ]]

probe=$FEATURE_OUTPUT/selection-probe
project=$probe/project
mkdir "$probe"
mkdir -p "$project/.devcontainer" "$probe/settings" "$probe/docker" "$probe/bin" "$probe/tmp"
install -m 0700 tests/native-cli/fixture/observe-native.sh "$probe/bin/devcontainer"
config=$project/.devcontainer/devcontainer.json
printf '%s\n' '{"name":"CLI selection probe","image":"example.invalid/synthetic/probe:1","features":{}}' > "$config"
sha256sum "$config" > "$probe/config.sha256"

args=(read-configuration --workspace-folder "$project" --config "$config"
  --docker-path podman --docker-compose-path /usr/bin/false
  --mount-workspace-git-root=false --log-level trace)

export XDG_CONFIG_HOME=$probe/settings DOCKER_CONFIG=$probe/docker TMPDIR=$probe/tmp NO_COLOR=1
printf '%s %s\n' "$native" "$version" > "$probe/native.txt"
printf '%s\n' "$NATIVE_CHECK_BINARY" > "$probe/devcorator.txt"

observe() {
  local label=$1 binary=$2

  env "PATH=$probe/bin:$PATH" "ACTUAL_NATIVE_CLI=$native" \
    "NATIVE_ARGV=$probe/$label.last.argv" "NATIVE_CALLS=$probe/$label.calls" \
    "$binary" "${args[@]}" > "$probe/$label.stdout" 2> "$probe/$label.stderr"
}

"$native" "${args[@]}" > "$probe/direct.stdout" 2> "$probe/direct.stderr"
observe wrapped "$NATIVE_CHECK_BINARY"
cmp "$probe/direct.stdout" "$probe/wrapped.stdout"
jq -e '.configuration | .name == "CLI selection probe" and .image == "example.invalid/synthetic/probe:1"' \
  "$probe/wrapped.stdout" > /dev/null
printf '%s\0' --version "${args[@]}" > "$probe/wrapped.expected"
cmp "$probe/wrapped.expected" "$probe/wrapped.calls"
printf 'Native CLI %s: direct and delegated configuration reads exited 0.\n' "$version"

baseline=$(<"$pin")

if [[ "$DEV_TEST_CLI_VERSION" != "$baseline" ]]; then
  admission_exit=0
  observe ordinary "$ordinary" || admission_exit=$?
  printf '%s\n' "$admission_exit" > "$probe/ordinary.exit"
  [[ "$admission_exit" == 1 && ! -s "$probe/ordinary.stdout" ]]
  grep -F "Dev Container CLI admission: required @devcontainers/cli $baseline;" "$probe/ordinary.stderr"
  grep -F "observed \"$DEV_TEST_CLI_VERSION\"" "$probe/ordinary.stderr" > /dev/null
  printf '%s\0' --version > "$probe/ordinary.expected"
  cmp "$probe/ordinary.expected" "$probe/ordinary.calls"
fi

sha256sum -c "$probe/config.sha256"
