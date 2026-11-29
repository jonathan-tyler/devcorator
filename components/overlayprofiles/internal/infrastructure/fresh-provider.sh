#!/bin/sh
set -eu

if [ "${0##*/}" = compose ]; then
  printf '%s\n' 'devcorator: run requires a single-container definition, not Compose' >&2
  exit 1
fi

case "$1" in
  run|create)
    labels=0

    # Check only options that can defeat invocation ownership or disposition at
    # the final provider boundary, after native config expansion. Podman validates
    # the rest, including fixed names and collisions.
    for argument in "$@"; do
      case "$argument" in
        --replace=false|--rm=false) ;;
        --replace|--replace=*|--rm|--rm=*|--rmi|--rmi=*|--label-file|--label-file=*|\
        --pod|--pod=*|--pod-id-file|--pod-id-file=*|--requires|--requires=*)
          printf '%s\n' 'devcorator: project run arguments conflict with fresh container ownership or cleanup' >&2
          exit 1
          ;;
        "$DEVCORATOR_RUN_LABEL") labels=$((labels + 1)) ;;
        *devcorator.run=*)
          printf '%s\n' 'devcorator: project run arguments conflict with the invocation label' >&2
          exit 1
          ;;
      esac
    done

    if [ "$labels" -ne 1 ]; then
      printf '%s\n' 'devcorator: refusing allocation without the exact invocation label' >&2
      exit 1
    fi

    if ! (set -C; : > "${0%/*}/allocation-attempted"); then
      printf '%s\n' 'devcorator: refusing a second allocation for this invocation' >&2
      exit 1
    fi
    ;;
  compose|start|restart|rm|stop|kill|container|pod)
    printf '%s\n' 'devcorator: refusing existing-container actions during a fresh launch' >&2
    exit 1
    ;;
esac

exec "$DEVCORATOR_RUN_ENGINE" "$@"
