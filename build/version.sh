#!/usr/bin/env bash

require_build_version() {
  local version_pattern='^[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z-]+(\.[0-9A-Za-z-]+)*)?(\+[0-9A-Za-z-]+(\.[0-9A-Za-z-]+)*)?$'

  if [[ ! $1 =~ $version_pattern ]]; then
    printf 'Invalid build version: expected MAJOR.MINOR.PATCH with optional prerelease and build metadata.\n' >&2
    return 2
  fi
}
