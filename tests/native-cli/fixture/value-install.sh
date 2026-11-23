#!/bin/sh
set -eu

mkdir -p /usr/local/share
printf '%s:%s:%s\n' "$MARKER" "$VALUE" "$ENABLED" >> /usr/local/share/native-feature-values
