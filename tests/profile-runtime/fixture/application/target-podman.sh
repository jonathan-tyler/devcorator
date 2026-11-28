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

# Keep the native CLI's non-BuildKit scratch image inside this fixture's claim.
if [ "$1" = build ]; then
    shift
    remaining=$#
    content_image=

    while [ "$remaining" -gt 0 ]; do
        argument=$1
        shift

        case "$argument" in
            dev_container_feature_content_temp)
                argument="${APPLICATION_SUBJECT_NAME:?Supply the exclusively owned target name}-feature-content"
                ;;
            _DEV_CONTAINERS_FEATURE_CONTENT_SOURCE=dev_container_feature_content_temp)
                content_image="${APPLICATION_SUBJECT_NAME:?Supply the exclusively owned target name}-feature-content"
                argument="_DEV_CONTAINERS_FEATURE_CONTENT_SOURCE=$content_image"
                ;;
        esac

        set -- "$@" "$argument"
        remaining=$((remaining - 1))
    done

    if [ -n "$content_image" ]; then
        set -- --build-context "dev_container_feature_content_temp=container-image://$content_image" "$@"
    fi

    exec podman build "$@"
fi

exec podman "$@"
