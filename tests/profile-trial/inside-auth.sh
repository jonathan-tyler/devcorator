#!/usr/bin/env bash
set -euo pipefail

auth=$HOME/.local/share/opencode/auth.json
[[ -r $auth && ! -w $auth && $(stat -c '%a' "$auth") == 400 ]]
[[ $(< "$auth") == *'"synthetic"'* && $(< "$auth") == *'"api"'* ]]
printf 'Synthetic runtime auth is readable and read-only\n'
