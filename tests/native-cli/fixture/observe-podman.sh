#!/bin/sh
# Keep one NUL-delimited record per observed invocation; never rewrite engine arguments.
set -eu
{
    printf '%s\000' "$@"
    printf '\000'
} >> "$ENGINE_ARGV"
exec podman "$@"
