#!/usr/bin/env bash
# Run only in the selected source's default Dev Container.
set -euo pipefail

output=$1
version=$2
revision=$3
actual=$(git rev-parse HEAD)

if [[ ! -f /run/.containerenv || $(id -u) == 0 || $actual != "$revision" ]]; then
  printf 'Expected the selected source in its nonroot Dev Container.\n' >&2
  exit 1
fi

# shellcheck disable=SC1091
source build/version.sh
require_build_version "$version"

export GOENV=off GOWORK=off GOTOOLCHAIN=local
go mod download all
bash build/release.sh "$output/package" "$version" "$revision" /usr/share/licenses/golang
