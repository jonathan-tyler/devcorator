#!/usr/bin/env bash
# Application delivery workload; run only inside the default Dev Container.
set -euo pipefail

group=${1:-}
out=${2:-}
revision=${3:-}
lab=${4:-}

if [[ ! -f /run/.containerenv || $(id -u) == 0 || $HOME != /home/nonroot ]]; then
  printf 'Enter the default Dev Container before running delivery checks.\n' >&2
  exit 1
fi

assert_checkout() {
  local actual files

  actual=$(git rev-parse HEAD) || return "$?"
  files=$(git status --porcelain=v1 --untracked-files=all) || return "$?"

  if [[ ! $revision =~ ^[0-9a-f]{40}$ || $actual != "$revision" || -n $files ]]; then
    printf 'Expected a clean checkout at %s; found %s:\n%s\n' "$revision" "$actual" "$files" >&2
    return 1
  fi
}

check_static() {
  bash tests/container-checks.sh static || return "$?"
  git ls-files -z -- '*.sh' components/overlayprofiles/tests/fixtures/native-tools |
    xargs -0 -r shellcheck -x || return "$?"
  git diff --check || return "$?"
  git diff --cached --check
}

check_binary() {
  local output=$1

  mkdir -- "$output" || return "$?"
  go mod download all || return "$?"
  bash build/compile.sh "$output/devcorator" 0.0.0-dev "$revision" > "$output/build-info.txt" || return "$?"
  go version -m "$output/devcorator" > "$out/go-version.txt" || return "$?"

  local setting

  for setting in CGO_ENABLED=0 GOOS=linux GOARCH=amd64 GOAMD64=v1; do
    grep -E "build[[:space:]]+$setting$" "$out/go-version.txt" || return "$?"
  done

  "$output/devcorator" --help > "$out/help.txt" || return "$?"
  "$output/devcorator" registry --help > "$out/registry-help.txt" || return "$?"
  grep -F 'Registry management' "$out/help.txt" || return "$?"
  grep -F 'Usage:' "$out/registry-help.txt" || return "$?"
  (cd -- "$output" && sha256sum devcorator > SHA256SUMS && sha256sum --check SHA256SUMS)
}

run_group() {
  local name=$1
  shift
  local start=$SECONDS

  printf 'BEGIN %s %s\n' "$name" "$(date -u +%FT%TZ)"
  "$@" || return "$?"
  printf 'PASS %s elapsed=%ss\n' "$name" "$((SECONDS-start))"
}

case "$group" in
  static) check_static ;;
  unit) bash tests/container-checks.sh unit ;;
  binary)
    assert_checkout
    mkdir -- "$out"
    check_binary "$out/binary"
    ;;
  all)
    assert_checkout
    [[ $lab =~ ^[0-9a-f]{64}$ && -d $out && ! -e $out/artifact && ! -e $out/candidate ]]
    [[ $(podman info --format '{{.Host.Security.Rootless}} {{.Host.Arch}}') == 'true amd64' ]]
    environment=$(podman inspect --format '{{.Image}}' "$lab")
    [[ $environment =~ ^(sha256:)?[0-9a-f]{64}$ ]]

    run_group static check_static
    git show --check --format= "$revision" --
    run_group unit bash tests/container-checks.sh unit
    run_group binary check_binary "$out/candidate"
    run_group local-cache bash tests/delivery/feature-cache.sh local "$out" "$lab"
    run_group registry-cache bash tests/delivery/feature-cache.sh registry "$out" "$lab"
    run_group runtime bash tests/runtime-verify.sh

    assert_checkout
    config_sha=$(sha256sum < .devcontainer/devcontainer.json)
    cli=$(devcontainer --version)
    engine=$(podman version --format '{{.Server.Version}}')
    printf 'devcontainer_image=%s\ndevcontainer_config_sha256=%s\ndevcontainer_cli=%s\npodman_server=%s\n' \
      "$environment" "${config_sha%% *}" "$cli" "$engine" >> "$out/candidate/build-info.txt"
    mv -T -- "$out/candidate" "$out/artifact"
    ;;
  *) printf 'Usage: bash %s static|unit|binary NEW_OUTPUT REVISION|all OUTPUT REVISION LAB_ID\n' "$0" >&2; exit 2 ;;
esac
