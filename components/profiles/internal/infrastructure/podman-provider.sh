#!/bin/sh
set -eu

if [ "$1" = build ]; then
  shift
  exec podman build --jobs=1 --memory=512m "$@"
fi

exec podman "$@"
