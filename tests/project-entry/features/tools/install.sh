#!/bin/sh
set -eu

install -m 0755 project-tool /usr/local/bin/project-tool
cat /proc/sys/kernel/random/uuid > /usr/local/share/project-tools-receipt
printf 'Project tools installed\n'
