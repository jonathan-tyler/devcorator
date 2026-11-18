#!/bin/sh
set -eu

{
  printf 'selected child hook\n'
  pwd
  id -un
  printf '%s\n' "$PROJECT_SOURCE"
  cat ./resource.txt
} > /tmp/monorepo-hook.txt
