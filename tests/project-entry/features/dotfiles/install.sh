#!/bin/sh
set -eu

install -d -o "$_REMOTE_USER" -g "$_REMOTE_USER" /home/nonroot/.config/project-entry
install -m 0644 -o "$_REMOTE_USER" -g "$_REMOTE_USER" payload /home/nonroot/.config/project-entry/revision
printf 'Project dotfiles installed\n'
