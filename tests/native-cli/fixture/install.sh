#!/bin/sh
set -eu

mkdir -p /usr/local/share
printf '%s:%s\n' "$MARKER" "$VALUE" >> /usr/local/share/native-feature-markers
