#!/bin/sh
set -eu

# An independent install-time dependency oracle, not just an ordering declaration.
test "$(cat /usr/local/share/local-feature-order)" = tools-agent
test "$_REMOTE_USER" = nonroot
test "$_REMOTE_USER_HOME" = /home/nonroot
cp -R home/. "$_REMOTE_USER_HOME/"
chown -R nonroot:nonroot "$_REMOTE_USER_HOME/.config/profile-proof"
chmod 600 "$_REMOTE_USER_HOME/.config/profile-proof/marker"
printf 'dotfiles-agent\n' >> /usr/local/share/local-feature-order
