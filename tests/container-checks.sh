#!/usr/bin/env bash
# Container-only: invoke through the selected development container.
set -euo pipefail

[[ -f /run/.containerenv && $(id -u) != 0 && "$HOME" == /home/nonroot ]]

static() {
  local unformatted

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
