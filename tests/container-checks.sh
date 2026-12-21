#!/usr/bin/env bash
# Container-only: invoke through the selected development container.
set -euo pipefail

[[ -f /run/.containerenv && $(id -u) != 0 && "$HOME" == /home/nonroot ]]

reject_cli_version_literals() {
  local pattern=$1
  local matches code=0
  shift

  matches=$(grep -nHE -- "$pattern" "$@") || code=$?

  case "$code" in
    0)
      printf '%s\n' "$matches" >&2
      printf '%s\n' 'Derive the Dev Container CLI version from components/overlayprofiles/internal/core/devcontainer-cli-version.txt.' >&2
      return 1
      ;;
    1) return 0 ;;
    *) return "$code" ;;
  esac
}

check_shared_cli_pin() {
  local number='(0|[1-9][0-9]*)'
  local release="$number\.$number\.$number"
  local package_ref='@devcontainers/cli[[:space:]@`]+'
  local metadata='@devcontainers/cli.*"version"[[:space:]]*:[[:space:]]*"|version:[[:space:]]*"|(pinned|newer stable) '
  local probe="(TEST_CLI_VERSION|--version).*[[:space:]=\"']"
  local assertion='installed[[:space:]]*!=[[:space:]]*"|Contains\(stderr.String\(\), "|Println\("'

  # In dedicated admission and fixture files, any release literal would pin a CLI input.
  reject_cli_version_literals "(^|[^[:alnum:]_.])v?$release([^[:alnum:]_.]|$)" \
    cmd/devcorator/admission_test.go cmd/devcorator/testdata/event-cli.sh \
    components/overlayprofiles/internal/core/cli_admission.go \
    components/overlayprofiles/tests/fixtures/native-tools/devcontainer || return "$?"

  # In mixed consumers, match the CLI metadata, invocation or expectation rather than other versions.
  reject_cli_version_literals "($metadata)v?$release" \
    .devcontainer/cli-notice/main.go .devcontainer/cli-notice/main_test.go \
    .devcontainer/tests/notice_test.go || return "$?"

  reject_cli_version_literals "($package_ref|$probe|$assertion)v?$release" \
    cmd/devcorator/settings_test.go cmd/devcorator/start_events_test.go cmd/devcorator/run_command_test.go \
    components/overlayprofiles/overlay_profiles_test.go .devcontainer/tests/toolchain_test.go \
    .devcontainer/tests/notice_test.go || return "$?"

  reject_cli_version_literals "($package_ref|^[[:space:]]*(expected|cli_pin|pin|baseline)=[\"']?|devcontainer.*$probe)v?$release" \
    Containerfile .devcontainer/host/prepare-github-runner.sh .github/scripts/package-release.sh \
    tests/registry/native.sh tests/registry/client.sh \
    tests/cli-compatibility/campaign.sh tests/cli-compatibility/prepare.sh tests/cli-compatibility/probe.sh || return "$?"

  # Tagged upstream links and historical records are not statements of live support.
  reject_cli_version_literals "(tested|supported|admitted|pinned)[[:space:]]+(\`?@devcontainers/cli\`?|Dev Container CLI)[[:space:]]+v?$release" \
    docs/overlay-profile-application.md docs/development-environment.md docs/cli-compatibility.md
}

static() {
  local unformatted

  check_shared_cli_pin || return "$?"
  go version || return "$?"
  gopls version || return "$?"
  devcontainer --version || return "$?"

  # Generated and preserved output is not maintained Go source.
  unformatted=$(git ls-files -z -- '*.go' | xargs -0 -r gofmt -l) || return "$?"

  if [[ -n $unformatted ]]; then
    printf 'Unformatted Go files:\n%s\n' "$unformatted" >&2
    return 1
  fi

  node --check tests/registry/manifest.mjs || return "$?"
  go vet ./... ./.devcontainer/cli-notice
}

if (( $# > 1 )); then
  exit 2
fi

case "${1:-all}" in
  static) static ;;
  unit) go test -count=1 -v ./... ./.devcontainer/cli-notice ;;
  all)
    static
    go test -count=1 -v ./... ./.devcontainer/cli-notice
    ;;
  *) printf 'Usage: bash %s [all|static|unit]\n' "$0" >&2; exit 2 ;;
esac
