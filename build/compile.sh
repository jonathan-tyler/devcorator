#!/usr/bin/env bash
set -euo pipefail

if [[ $# != 3 || -z $1 ]]; then
  printf 'Usage: %s OUTPUT_FILE VERSION REVISION\n' "${0##*/}" >&2
  exit 2
fi

output=$1
version=$2
revision=$3
script_dir=$(CDPATH='' cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd -P)

# shellcheck source=build/version.sh
source "$script_dir/version.sh"
require_build_version "$version"

if [[ ! $revision =~ ^[0-9a-f]{40}$ && ! ( $revision == unversioned && $version == 0.0.0-dev ) ]]; then
  printf 'Invalid build revision: expected a full Git commit ID (or unversioned for 0.0.0-dev).\n' >&2
  exit 2
fi

if [[ $output != /* ]]; then
  output=$PWD/$output
fi

if [[ -e $output || -L $output ]]; then
  printf 'Build output already exists: %s\n' "$output" >&2
  exit 2
fi

cd -- "$script_dir/.."

if [[ ! -f go.mod || ! -f go.sum ]]; then
  printf 'Expected go.mod and go.sum in the source tree.\n' >&2
  exit 2
fi

# The caller selects the installed compiler on PATH and provisions its module cache.
unset GOROOT
export GOENV=off GOWORK=off GOFLAGS='' GOTOOLCHAIN=local GOTELEMETRY=off
export GOPROXY=off GONOPROXY=none GOSUMDB=off GOPRIVATE='' GONOSUMDB=none GOVCS='*:off'
export GOOS=linux GOARCH=amd64 GOAMD64=v1 CGO_ENABLED=0 GOEXPERIMENT='' GOFIPS140=off

compiler=$(go env GOVERSION)
go mod verify >&2
go build -p=2 -mod=readonly -buildvcs=false -trimpath -ldflags=-s -o "$output" ./cmd/devcorator

printf 'version=%s\nrevision=%s\ncompiler=%s\ntarget=linux/amd64\n' "$version" "$revision" "$compiler"
