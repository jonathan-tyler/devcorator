#!/bin/sh
set -eu

printf '%s\n' "$0" >> "$ENGINE_OBSERVATIONS"
exec /usr/local/bin/podman "$@"
