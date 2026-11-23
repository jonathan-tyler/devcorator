#!/bin/sh
set -eu

# Observe only this caller's engine attempts, not unrelated activity on the shared engine.
if [ -n "${APPLICATION_ENGINE_TRACE:-}" ]; then
    printf '%s\0' "$@" >> "$APPLICATION_ENGINE_TRACE"
fi

# Bound only this synthetic campaign's launches; image metadata cannot supply runArgs.
if [ "$1" = run ]; then
    shift
    : "${APPLICATION_SUBJECT_NAME:?Supply the exclusively owned target name}"
    exec podman run "--name=$APPLICATION_SUBJECT_NAME" --cpus=1 --memory=512m \
        --pids-limit=128 --security-opt=no-new-privileges "$@"
fi

exec podman "$@"
