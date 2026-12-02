#!/usr/bin/env bash
set -euo pipefail

if [[ $# != 4 || -z $1 || -z $2 || ! $3 =~ ^[0-9a-f]{40}$ || -z $4 ]]; then
  printf 'Usage: %s OUTPUT_DIRECTORY VERSION FULL_COMMIT_ID GO_LICENSE_DIRECTORY\n' "${0##*/}" >&2
  exit 2
fi

output=$1
version=$2
revision=$3
go_licenses=$4
root=$(CDPATH='' cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd -P)

# shellcheck source=build/version.sh
source "$root/build/version.sh"
require_build_version "$version"

if [[ ! -s $go_licenses/LICENSE || ! -s $go_licenses/PATENTS ]]; then
  printf 'Expected LICENSE and PATENTS for the selected Go compiler.\n' >&2
  exit 2
fi

# Read the named commit in this checkout, not Git state supplied by the environment.
unset GIT_DIR GIT_WORK_TREE GIT_COMMON_DIR GIT_OBJECT_DIRECTORY GIT_ALTERNATE_OBJECT_DIRECTORIES
export GIT_NO_REPLACE_OBJECTS=1

if [[ ! -e $root/.git ]] || [[ $(git -C "$root" cat-file -t "$revision") != commit ]]; then
  printf 'Expected a full commit ID present in the source checkout.\n' >&2
  exit 2
fi

# Keep the exact source tree and bundle staging files separate from deliverable archives.
mkdir -- "$output"
work=$output/work
bundle=$work/bundle
mkdir -- "$work" "$work/source" "$bundle" "$bundle/go"

git -C "$root" archive --format=tar "$revision" | gzip -n > "$work/source.tar.gz"
tar -xzf "$work/source.tar.gz" -C "$work/source"
bash "$work/source/build/compile.sh" "$bundle/devcorator" "$version" "$revision" > "$bundle/build-info.txt"

source_archive=devcorator-$version-source.tar.gz
binary_archive=devcorator-$version-linux-amd64.tar.gz
mv -- "$work/source.tar.gz" "$output/$source_archive"

cp -- "$go_licenses/LICENSE" "$go_licenses/PATENTS" "$bundle/go/"
cp -- "$work/source/LICENSE.md" "$work/source/THIRD_PARTY_NOTICES.md" "$bundle/"

source_sum=$(sha256sum < "$output/$source_archive")
executable_sum=$(sha256sum < "$bundle/devcorator")
printf 'source_archive=%s\nsource_sha256=%s\nexecutable_sha256=%s\n' \
  "$source_archive" "${source_sum%% *}" "${executable_sum%% *}" >> "$bundle/build-info.txt"

tar -C "$bundle" -czf "$output/$binary_archive" devcorator LICENSE.md THIRD_PARTY_NOTICES.md go build-info.txt
(cd -- "$output" && sha256sum -- "$source_archive" "$binary_archive" > SHA256SUMS)
