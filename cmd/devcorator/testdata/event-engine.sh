#!/bin/sh
set -eu

case "$1" in
  info) printf 'true amd64\n' ;;
  ps) ;;
  events)
    printf '%s\000' "${0##*/}" "$@" > "$SUBSCRIPTION"
    printf 'native stdout\n'
    printf 'native stderr\n' >&2
    exit 27
    ;;
  *) exit 99 ;;
esac
