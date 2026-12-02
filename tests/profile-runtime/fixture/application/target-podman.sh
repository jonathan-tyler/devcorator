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
    exec podman run --pull=never "--name=$APPLICATION_SUBJECT_NAME" --cpus=1 --memory=512m \
        --pids-limit=128 --security-opt=no-new-privileges "$@"
fi

# Keep the native CLI's non-BuildKit scratch image inside this fixture's claim.
if [ "$1" = build ]; then
    shift
    : "${APPLICATION_OWNED_TAGS:?Select the owned image claim journal}"
    : "${APPLICATION_FIXTURE_OWNER:?Supply the test image owner}"
    remaining=$#
    content_image=
    tag_value=false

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

        if [ "$tag_value" = true ]; then
            tag=$argument
            tag_value=false
        else
            tag=

            case "$argument" in
                -t|--tag) tag_value=true ;;
                --tag=*) tag=${argument#--tag=} ;;
            esac
        fi

        if [ -n "$tag" ]; then
            tag=${tag#localhost/}

            case "$tag" in
                vsc-*|devcorator-feature-content-devcorator-effective-*|"${APPLICATION_SUBJECT_NAME:?}-feature-content"|"${APPLICATION_SUBJECT_NAME:?}-project:latest") ;;
                *) printf 'Refusing unexpected fixture image tag: %s\n' "$tag" >&2; exit 1 ;;
            esac

            tag="localhost/$tag"

            case "$tag" in
                *:*) ;;
                *) tag="$tag:latest" ;;
            esac

            exists=0
            podman image exists "$tag" || exists=$?

            if [ "$exists" -eq 0 ]; then
                owner=$(podman image inspect --format '{{index .Labels "devcorator.fixture-owner"}}' "$tag")

                if [ "$owner" != "$APPLICATION_FIXTURE_OWNER" ] || ! grep -Fxq -- "$tag" "$APPLICATION_OWNED_TAGS"; then
                    printf 'Refusing to overwrite an unowned image tag: %s\n' "$tag" >&2
                    exit 1
                fi
            elif [ "$exists" -ne 1 ]; then
                printf 'Cannot check fixture image tag %s (exists exit %s)\n' "$tag" "$exists" >&2
                exit 1
            elif ! grep -Fxq -- "$tag" "$APPLICATION_OWNED_TAGS"; then
                printf '%s\n' "$tag" >> "$APPLICATION_OWNED_TAGS"
            fi
        fi

        set -- "$@" "$argument"
        remaining=$((remaining - 1))
    done

    [ "$tag_value" = false ] || exit 1

    if [ -n "$content_image" ]; then
        set -- --build-context "dev_container_feature_content_temp=container-image://$content_image" "$@"
    fi

    exec podman build --pull=never --network=none --label "devcorator.fixture-owner=$APPLICATION_FIXTURE_OWNER" "$@"
fi

case "$1 ${2:-}" in
    'image pull'|'image push'|'image tag'|'image untag'|'image rm'|pull\ *|push\ *|tag\ *|rmi\ *)
        printf 'Refusing off-scope fixture engine operation: %s %s\n' "$1" "${2:-}" >&2
        exit 1
        ;;
esac

exec podman "$@"
