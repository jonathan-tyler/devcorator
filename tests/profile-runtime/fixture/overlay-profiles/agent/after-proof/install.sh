#!/usr/bin/env bash
set -euo pipefail

[[ $(</usr/local/share/profile-install-order.txt) == proof ]]
printf 'after-proof\n' >> /usr/local/share/profile-install-order.txt
