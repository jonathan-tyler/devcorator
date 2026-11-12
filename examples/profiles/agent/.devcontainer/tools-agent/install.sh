#!/usr/bin/env bash
set -euo pipefail

if [[ $(id -u) != 0 || $(uname -m) != x86_64 ]]; then
  printf 'Agent tools require root during build on Linux amd64.\n' >&2
  exit 1
fi

source_dir=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)

# shellcheck source=examples/profiles/agent/.devcontainer/tools-agent/release.env
source "$source_dir/release.env"

if [[ ! "$OPENCODE_VERSION" =~ ^1\.[0-9]+\.[0-9]+$ || ! "$OPENCODE_SHA256" =~ ^[a-f0-9]{64}$ ||
  ! "$OPENCODE_LICENSE_SHA256" =~ ^[a-f0-9]{64}$ ]]; then
  printf 'An exact stable major-1 release and SHA-256 are required.\n' >&2
  exit 1
fi

# Signed packages come from the consumer's configured Hummingbird/Fedora repositories.
dnf install -y --setopt=gpgcheck=1 --setopt=install_weak_deps=False \
  --setopt="reposdir=/etc/yum.repos.d,$source_dir/repositories" \
  zsh tesseract tesseract-langpack-eng ImageMagick dejavu-sans-fonts \
  git git-delta vim-minimal curl ca-certificates tar gzip
dnf clean all

archive=$(mktemp -d)

trap 'rm -f "$archive/opencode.tar.gz" "$archive/opencode" "$archive/LICENSE"; rmdir "$archive"' EXIT
curl --fail --location --retry 3 --proto '=https' --tlsv1.2 \
  "https://github.com/anomalyco/opencode/releases/download/v${OPENCODE_VERSION}/opencode-linux-x64.tar.gz" \
  --output "$archive/opencode.tar.gz"
printf '%s  %s\n' "$OPENCODE_SHA256" "$archive/opencode.tar.gz" | sha256sum --check
tar -xzf "$archive/opencode.tar.gz" -C "$archive" opencode
install -m 0755 "$archive/opencode" /usr/local/bin/opencode

curl --fail --location --retry 3 --proto '=https' --tlsv1.2 \
  "https://raw.githubusercontent.com/anomalyco/opencode/v${OPENCODE_VERSION}/LICENSE" \
  --output "$archive/LICENSE"
printf '%s  %s\n' "$OPENCODE_LICENSE_SHA256" "$archive/LICENSE" | sha256sum --check
install -D -m 0644 "$archive/LICENSE" /usr/local/share/licenses/opencode/LICENSE

# Build-time startup must not create root-owned application state in the consumer's home.
[[ $(env -u XDG_DATA_HOME -u XDG_STATE_HOME -u XDG_CACHE_HOME HOME=/root opencode --version) == "$OPENCODE_VERSION" ]]
printf 'Agent tools installed: vi=%s OpenCode=%s\n' "$(command -v vi)" "$OPENCODE_VERSION"
rpm -q zsh tesseract ImageMagick git git-delta vim-minimal
