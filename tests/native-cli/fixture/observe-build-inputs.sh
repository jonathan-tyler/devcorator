#!/usr/bin/env bash
# Observe the real CLI and engine before exec; never provide synthetic results.
set -euo pipefail

if [[ ${0##*/} == devcontainer ]]; then
    if [[ $1 == up ]]; then
        trace=$(mktemp "$BOUNDARY_TRACE/native-up.XXXXXX")
        printf '%s\0' "$@" > "$trace"
        find "$TMPDIR" -type f -exec sha256sum {} + > "$trace.files"
        grep_exit=0
        grep -arlF -f "$BOUNDARY_MARKERS" "$TMPDIR" > "$trace.forbidden" || grep_exit=$?
        [[ $grep_exit == 0 || $grep_exit == 1 ]]
        grep -arlF 'allowed profile resource' "$TMPDIR" > "$trace.allowed"
    fi

    exec "$BOUNDARY_NATIVE" "$@"
fi

if [[ $1 == build || ( $1 == buildx && ${2:-} == build ) ]]; then
    trace=$(mktemp "$BOUNDARY_TRACE/engine-build.XXXXXX")
    printf '%s\0' "$PWD" "$@" > "$trace"
    argv=("$@")

    for ((i=1; i<${#argv[@]}; i++)); do
        case ${argv[i]} in
            -t|--tag)
                tag=${argv[i+1]}
                # Only fixture-derived or staged-definition tags may reach the engine.
                # Refuse the native fallback's fixed shared tag before any write.
                [[ $tag == vsc-* || $tag == devcorator-feature-content-devcorator-effective-* ]]
                exists=0
                "$BOUNDARY_ENGINE" image exists "$tag" || exists=$?
                [[ $exists == 1 ]]
                printf '%s\n' "$tag" >> "$trace.owned-tags"
                ((i+=1))
                ;;
        esac
    done
fi

exec "$BOUNDARY_ENGINE" "$@"
