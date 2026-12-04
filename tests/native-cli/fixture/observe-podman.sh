#!/bin/sh
# Keep one NUL-delimited record per observed invocation; never rewrite engine arguments.
set -eu

# Devcorator also queries Podman itself before delegating to the CLI.
if [ "${NATIVE_CLI_DELEGATION:-}" = 1 ]; then
    {
        printf '%s\000' "$@"
        printf '\000'
    } >> "$ENGINE_ARGV"
fi

exec podman "$@"
