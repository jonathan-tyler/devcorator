#!/usr/bin/env bash
# Container-only: inspect the unmodified pinned Feature base, never the host.
set -euo pipefail

[[ $(uname -m) == x86_64 ]]
command -v bash dnf

if command -v jq || rpm -q jq; then
  printf 'jq is already present in the selected base; stop rather than substitute a package.\n' >&2
  exit 1
fi

while IFS= read -r line; do
  printf '%s\n' "$line"
done < /etc/yum.repos.d/hummingbird.repo

dnf --repo=public-hummingbird-x86_64-rpms repoquery jq
printf 'Base jq absence and signed repository configuration inspected.\n'
