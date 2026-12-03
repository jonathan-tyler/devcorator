#!/bin/sh
set -eu

printf '%s\n' "$VALUE" > /usr/local/share/cache-dotfiles
cat /proc/sys/kernel/random/uuid > /usr/local/share/cache-dotfiles-receipt
printf 'Cache dotfiles installed\n'
