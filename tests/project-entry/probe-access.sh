#!/usr/bin/env bash
# Safe local transport probe, not a harness or worker completion.
set -euo pipefail

[[ $(pwd -P) == "$1" && $(id -un) == nonroot ]]
instructions=$2/instructions.txt

if [[ ${3:-} == missing ]]; then
  instructions=$2/missing
fi

[[ -r "$instructions" ]] || { printf 'Instructions unavailable\n' >&2; exit 1; }
[[ $(< "$instructions") == 'Read the synthetic skill and use the permitted tool.' ]]
[[ $(< "$2/skills/synthetic.md") == 'Use project-tool to print synthetic-tool.' ]]
[[ $(project-tool) == synthetic-tool ]]
printf 'synthetic-access-only\n' > "$2/result.txt"
