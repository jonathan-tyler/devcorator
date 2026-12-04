#!/bin/sh
# Observe the external process boundary, then execute the unmodified installed CLI.
set -eu
printf '%s\000' "$@" > "$NATIVE_ARGV"

if [ -n "${NATIVE_CALLS:-}" ]; then
    printf '%s\000' "$@" >> "$NATIVE_CALLS"
fi

export NATIVE_CLI_DELEGATION=1

if [ "$1" = up ] && [ -n "${NATIVE_UP_STDOUT:-}" ]; then
    exit_code=0
    "$ACTUAL_NATIVE_CLI" "$@" > "$NATIVE_UP_STDOUT" || exit_code=$?
    cat "$NATIVE_UP_STDOUT"
    exit "$exit_code"
fi

exec "$ACTUAL_NATIVE_CLI" "$@"
