#!/bin/sh
set -eu

printf '%s\n' "$VALUE" > /usr/local/share/cache-tools
cat /proc/sys/kernel/random/uuid > /usr/local/share/cache-tools-receipt
printf 'Cache tools installed\n'
