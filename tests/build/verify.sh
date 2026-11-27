#!/usr/bin/env bash
# Run inside the default development environment with a populated module cache.
set -euo pipefail

if [[ $# != 2 ]]; then
  printf 'Usage: %s NEW_CHECK_DIRECTORY FULL_COMMIT_ID\n' "${0##*/}" >&2
  exit 2
fi

output=$1
revision=$2
version=0.0.0-rc.1
go_licenses=/usr/share/licenses/golang
root=$(CDPATH='' cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../.." && pwd -P)
mkdir -- "$output"

reject_input() {
  local diagnostic=$1
  shift
  local code=0

  bash "$root/build/compile.sh" "$@" > "$output/invalid.log" 2>&1 || code=$?
  [[ $code == 2 ]] || return 1
  grep -F -- "$diagnostic" "$output/invalid.log"
}

reject_input 'OUTPUT_FILE VERSION REVISION' "$output/rejected" "$version"
reject_input 'OUTPUT_FILE VERSION REVISION' '' "$version" "$revision"
reject_input 'Invalid build version' "$output/rejected" '' "$revision"
reject_input 'Invalid build version' "$output/rejected" ../invalid "$revision"
reject_input 'Invalid build revision' "$output/rejected" "$version" ''
reject_input 'Invalid build revision' "$output/rejected" "$version" unversioned
reject_input 'Invalid build revision' "$output/rejected" "$version" short
[[ ! -e $output/rejected ]]

code=0
bash "$root/build/release.sh" "$output/release" ../invalid "$revision" "$go_licenses" \
  > "$output/invalid-release.log" 2>&1 || code=$?
[[ $code == 2 && ! -e $output/release ]]
grep -F 'Invalid build version' "$output/invalid-release.log"

code=0
bash "$root/build/release.sh" "$output/rejected" "$version" "$revision" "$output/missing-licenses" \
  > "$output/missing-licenses.log" 2>&1 || code=$?
[[ $code == 2 && ! -e $output/rejected ]]
grep -F 'Expected LICENSE and PATENTS' "$output/missing-licenses.log"

GOFLAGS=-mod=vendor GOWORK=/nonexistent GOPROXY=http://127.0.0.1:1 \
  GOOS=windows GOARCH=arm64 CGO_ENABLED=1 \
  bash "$root/build/release.sh" "$output/release" "$version" "$revision" "$go_licenses"

release=$output/release
source_archive=devcorator-$version-source.tar.gz
binary_archive=devcorator-$version-linux-amd64.tar.gz
bundle=$output/extracted
mkdir -- "$bundle"
(cd -- "$release" && sha256sum -c SHA256SUMS)
tar -xzf "$release/$binary_archive" -C "$bundle"
[[ -z $(find "$release/work/source" -name .git -print -quit) ]]
gzip -dc "$release/$source_archive" > "$output/source.tar"
source_commit=$(git get-tar-commit-id < "$output/source.tar")
[[ $source_commit == "$revision" ]]
cmp -- "$bundle/LICENSE.md" "$release/work/source/LICENSE.md"
cmp -- "$bundle/THIRD_PARTY_NOTICES.md" "$release/work/source/THIRD_PARTY_NOTICES.md"
cmp -- "$bundle/go/LICENSE" "$go_licenses/LICENSE"
cmp -- "$bundle/go/PATENTS" "$go_licenses/PATENTS"

source_sum=$(sha256sum < "$release/$source_archive")
executable_sum=$(sha256sum < "$bundle/devcorator")
for field in "version=$version" "revision=$revision" 'target=linux/amd64' \
  "source_archive=$source_archive" "source_sha256=${source_sum%% *}" "executable_sha256=${executable_sum%% *}"; do
  grep -Fx -- "$field" "$bundle/build-info.txt"
done

compiler=$(go version "$bundle/devcorator")
grep -Fx -- "compiler=${compiler##*: }" "$bundle/build-info.txt"
go version -m "$bundle/devcorator" > "$output/go-version.txt"

for setting in CGO_ENABLED=0 GOOS=linux GOARCH=amd64 GOAMD64=v1; do
  grep -E "build[[:space:]]+$setting$" "$output/go-version.txt"
done

"$bundle/devcorator" --help > "$output/help.txt"
"$bundle/devcorator" registry --help > "$output/registry-help.txt"
grep -F 'Registry management' "$output/help.txt"
grep -F 'Usage:' "$output/registry-help.txt"
