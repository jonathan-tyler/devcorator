#!/usr/bin/env bash
# Verify the archives independently of the builder's staging tree.
set -euo pipefail
export LC_ALL=C

output=$1
version=$2
revision=$3
source_root=$PWD
package=$output/package
proof=$output/proof
source_archive=devcorator-$version-source.tar.gz
binary_archive=devcorator-$version-linux-amd64.tar.gz
go_licenses=/usr/share/licenses/golang

for file in "$source_archive" "$binary_archive" SHA256SUMS; do
  [[ -f $package/$file && ! -L $package/$file ]]
done

mkdir -- "$proof" "$proof/binary"

# Require exactly the two complete archive digests before interpreting the manifest.
(cd "$package" && sha256sum -- "$source_archive" "$binary_archive" | sort) > "$proof/expected-sums.txt"
sort -- "$package/SHA256SUMS" | cmp "$proof/expected-sums.txt" -
(cd "$package" && sha256sum --check --strict SHA256SUMS)

gzip -dc -- "$package/$source_archive" > "$proof/source.tar"
source_commit=$(git get-tar-commit-id < "$proof/source.tar")

if [[ $source_commit != "$revision" ]]; then
  printf 'Source archive commit mismatch: expected %s, got %s.\n' "$revision" "$source_commit" >&2
  exit 1
fi

printf 'Source archive commit: %s\n' "$source_commit"
tar -tzf "$package/$binary_archive" | sort > "$proof/binary-entries.txt"
printf '%s\n' LICENSE.md THIRD_PARTY_NOTICES.md build-info.txt devcorator go/ go/LICENSE go/PATENTS |
  cmp "$proof/binary-entries.txt" -
tar -xzf "$package/$binary_archive" -C "$proof/binary"

cd "$proof/binary"

for file in LICENSE.md THIRD_PARTY_NOTICES.md build-info.txt devcorator go/LICENSE go/PATENTS; do
  [[ -s $file && ! -L $file ]]
done

git -C "$source_root" show "$revision:LICENSE.md" | cmp LICENSE.md -
git -C "$source_root" show "$revision:THIRD_PARTY_NOTICES.md" | cmp THIRD_PARTY_NOTICES.md -
cmp go/LICENSE "$go_licenses/LICENSE"
cmp go/PATENTS "$go_licenses/PATENTS"

# Check ELF class, byte order and machine independently of the Go build metadata.
elf_header=$(od -An -v -tx1 -N20 -w20 devcorator)
read -r -a elf <<< "$elf_header"
[[ ${elf[*]:0:7} == '7f 45 4c 46 02 01 01' && ${elf[*]:18:2} == '3e 00' ]]
printf 'Executable header (ELF64, little-endian, x86-64):%s\n' "$elf_header"

export GOENV=off GOTOOLCHAIN=local
compiler=$(go env GOVERSION)
go version -m ./devcorator > "$proof/go-version.txt"
grep -Fx -- "./devcorator: $compiler" "$proof/go-version.txt"

for setting in GOOS=linux GOARCH=amd64 CGO_ENABLED=0; do
  grep -E "^[[:space:]]+build[[:space:]]+$setting$" "$proof/go-version.txt"
done

./devcorator --help > "$proof/help.txt"
./devcorator registry --help > "$proof/registry-help.txt"
grep -F 'Registry management' "$proof/help.txt"
grep -F 'Usage:' "$proof/registry-help.txt"

source_sum=$(sha256sum < "$package/$source_archive")
executable_sum=$(sha256sum < devcorator)

for entry in "version=$version" "revision=$revision" "target=linux/amd64" "compiler=$compiler" \
  "source_archive=$source_archive" "source_sha256=${source_sum%% *}" "executable_sha256=${executable_sum%% *}"; do
  actual=$(grep "^${entry%%=*}=" build-info.txt)

  if [[ $actual != "$entry" ]]; then
    printf 'Unexpected build metadata for %s.\n' "${entry%%=*}" >&2
    exit 1
  fi

  printf '%s\n' "$actual"
done
