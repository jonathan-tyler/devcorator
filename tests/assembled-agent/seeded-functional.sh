#!/usr/bin/env bash
set -euo pipefail
# All scratch state lives in the disposable target, never the mounted source.
work=$(mktemp -d)
magick -size 900x180 xc:white -font DejaVu-Sans -fill black -pointsize 64 \
  -gravity center -annotate 0 'SYNTHETIC 31415' "$work/input.png"
ocr=$(tesseract "$work/input.png" stdout)
test "$ocr" = 'SYNTHETIC 31415'
magick "$work/input.png" -resize 450x90! "$work/resized.png"
dimensions=$(magick identify -format '%wx%h' "$work/resized.png")
test "$dimensions" = 450x90
mkdir "$work/repo"
git -C "$work/repo" init -q
git -C "$work/repo" -c user.name=Synthetic -c user.email=synthetic@example.test \
  commit --allow-empty -qm initial
printf 'before\n' > "$work/repo/file"
git -C "$work/repo" add file
git -C "$work/repo" -c user.name=Synthetic -c user.email=synthetic@example.test commit -qm content
printf 'after\n' > "$work/repo/file"
git -C "$work/repo" diff --color=always | delta --paging=never
printf 'before\n' > "$work/edit"
vi -u NONE -i NONE -n -es "$work/edit" -c '%s/before/after/' -c wq
test "$(< "$work/edit")" = after
printf 'synthetic-functionality-passed\n'
