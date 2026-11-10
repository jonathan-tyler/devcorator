#!/usr/bin/env bash
set -euo pipefail

auth=$HOME/.local/share/opencode/auth.json
[[ -r $auth && ! -w $auth && $(stat -c '%a' "$auth") == 400 ]]
jq -e '.synthetic.type == "api" and (.synthetic.key | length) > 0' "$auth" >/dev/null
printf 'Synthetic runtime auth is readable and read-only\n'
