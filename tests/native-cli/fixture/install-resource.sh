#!/bin/sh
set -eu

payload=$(cat resource.txt)
printf '%s:%s:%s\n' "$MARKER" "$VALUE" "$payload" >> /usr/local/share/native-reference-markers
