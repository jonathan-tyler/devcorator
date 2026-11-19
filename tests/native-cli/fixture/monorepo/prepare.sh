#!/bin/sh
set -eu

{
  pwd
  id -un
  cat ./resource.txt
} > "$1"
