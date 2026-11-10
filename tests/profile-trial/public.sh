#!/usr/bin/env bash
set -euo pipefail

repo=$(realpath "$(dirname "${BASH_SOURCE[0]}")/../..")
runner=$repo/profile-trial/run.sh

bash "$runner" --help

if bash "$runner" try-profile; then
  printf 'Missing profile accepted\n' >&2
  exit 1
fi

if bash "$runner" finish-profile --outcome automatic; then
  printf 'Machine-inferred verdict accepted\n' >&2
  exit 1
fi

if bash "$runner" finish-profile --note 'private arbitrary content'; then
  printf 'Unbounded note accepted\n' >&2
  exit 1
fi

if bash "$runner" try-profile "$repo/examples/profiles/agent/.devcontainer" --auth-secret ''; then
  printf 'Explicit empty auth override accepted\n' >&2
  exit 1
fi

just --justfile "$repo/justfile" --list devcontainer
just --justfile "$repo/justfile" devcontainer try-profile --help
printf 'Public validation and recipe dispatch passed\n'
