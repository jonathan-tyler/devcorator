#!/usr/bin/env bash
set -euo pipefail

if [[ $(id -u) != 0 ]]; then
  printf 'This Feature must run as root during the container build.\n' >&2
  exit 1
fi

dnf install -y --repo=public-hummingbird-x86_64-rpms \
  --setopt=gpgcheck=1 --setopt=install_weak_deps=False jq
dnf clean all
printf 'Tools installed: %s\n' "$(jq --version)"
