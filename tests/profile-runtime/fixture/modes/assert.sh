#!/bin/sh
set -eu

test "$(id -un)" = nonroot
test "$HOME" = /home/nonroot
test "$(cat /usr/local/share/image-origin)" = "$1"
test "$(cat /home/nonroot/.config/profile-proof/marker)" = 'synthetic home-relative payload'
test "$(stat -c '%U:%G %a' /home/nonroot/.config/profile-proof/marker)" = 'nonroot:nonroot 600'
test "$(cat /usr/local/share/local-feature-order)" = "$(printf 'tools-agent\ndotfiles-agent')"
test "$(cat /usr/local/share/tools-message)" = profile-tools
test ! -S /run/podman/podman.sock

if [ "$1" != portable-profile-image ]; then
    test "$(cat /usr/local/share/project-option)" = project-wins
fi

printf '%s|%s|%s|%s\n' "$(id -un)" "$HOME" "$PWD" "$(cat /usr/local/share/image-origin)"
stat -c '%U:%G %a %n' /home/nonroot/.config/profile-proof/marker
cat /home/nonroot/.config/profile-proof/marker /usr/local/share/local-feature-order
