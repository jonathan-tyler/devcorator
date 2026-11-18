#!/bin/sh
set -eu

printf '%s\n' "$MESSAGE" > /usr/local/share/tools-message
printf 'tools-agent\n' >> /usr/local/share/local-feature-order
