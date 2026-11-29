#!/bin/sh
set -eu

mkdir -p /usr/local/share/path-proof
cp payload "/usr/local/share/path-proof/$KIND"
chmod 644 "/usr/local/share/path-proof/$KIND"
