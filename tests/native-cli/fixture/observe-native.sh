#!/bin/sh
# Observe the external process boundary, then execute the unmodified installed CLI.
set -eu
printf '%s\000' "$@" > "$NATIVE_ARGV"
exec "$ACTUAL_NATIVE_CLI" "$@"
