#!/usr/bin/env bash
set -euo pipefail

[[ ${MESSAGE:?} == selected-option ]]
install -d /usr/local/share
printf '%s:%s\n' "$MESSAGE" "$(<resource.txt)" > /usr/local/share/profile-proof.txt
