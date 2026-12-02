#!/usr/bin/env bash
# Lab-only: prepare independent CLI and Devcorator subjects without changing the checkout.
set -euo pipefail

[[ -f /run/.containerenv && "$HOME" == /home/nonroot && $(id -u) != 0 ]]
[[ $# == 3 ]] || { printf 'Usage: bash %s OWNED_OUTPUT BASELINE_VERSION CANDIDATE_VERSION\n' "$0" >&2; exit 2; }
repo=$(realpath "$(dirname "${BASH_SOURCE[0]}")/../..")
cd "$repo"
run=$(realpath -e "$1")
baseline=$2
candidate=$3
version_pattern='^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$'
pin=components/overlayprofiles/internal/core/devcontainer-cli-version.txt
[[ "$run" == "$repo/tests/output/"* && -O "$run" && -z $(find "$run" -mindepth 1 -maxdepth 1 -print -quit) ]]
[[ "$baseline" =~ $version_pattern && "$candidate" =~ $version_pattern && "$baseline" != "$candidate" ]]
[[ -z $(git status --porcelain=v1 --untracked-files=all) && $(<"$pin") == "$baseline" ]]
revision=$(git rev-parse HEAD)
ordinary=$(type -P devcontainer)
[[ $("$ordinary" --version) == "$baseline" ]]
ordinary_bundle=$(realpath -e "$ordinary")
sha256sum "$ordinary_bundle" > "$run/baseline-cli.sha256"
printf '%s\n' "$revision" > "$run/revision.txt"

mkdir "$run/baseline" "$run/candidate" "$run/npm-home"
touch "$run/npmrc" "$run/npm-globalrc"
npm_isolated=(env -i "PATH=$PATH" "HOME=$run/npm-home" npm
  --userconfig="$run/npmrc" --globalconfig="$run/npm-globalrc"
  --cache="$run/npm-cache" --registry=https://registry.npmjs.org)

"${npm_isolated[@]}" --version > "$run/npm-version.txt"
"${npm_isolated[@]}" view "@devcontainers/cli@$candidate" version dist.integrity --json > "$run/npm-identity.json"
"${npm_isolated[@]}" install --prefix "$run/tools" --save-exact --ignore-scripts --no-audit --no-fund "@devcontainers/cli@$candidate"
lock=$run/tools/package-lock.json
integrity=$(jq -er --arg version "$candidate" 'select(.version == $version) | ."dist.integrity" | select(startswith("sha512-"))' "$run/npm-identity.json")
jq -e --arg version "$candidate" --arg integrity "$integrity" \
  '.packages["node_modules/@devcontainers/cli"] | .version == $version and .integrity == $integrity' "$lock" >/dev/null
selected=$run/tools/node_modules/.bin/devcontainer
[[ $("$selected" --version) == "$candidate" ]]
sha256sum "$(realpath -e "$selected")" "$lock" > "$run/candidate-cli.sha256"
printf 'baseline=%s %s\ncandidate=%s %s\n' "$ordinary" "$baseline" "$selected" "$candidate" > "$run/cli-selection.txt"

# A full independent checkout includes internal/, go.sum and all embedded build inputs.
git clone --shared --no-tags "$repo" "$run/source"
[[ $(git -C "$run/source" rev-parse HEAD) == "$revision" && -z $(git -C "$run/source" status --porcelain=v1 --untracked-files=all) ]]
printf '%s\n' "$candidate" > "$run/source/$pin"
git -C "$run/source" diff --no-ext-diff --no-textconv "$revision" -- > "$run/candidate-source.diff"
[[ $(git -C "$run/source" status --porcelain=v1 --untracked-files=all) == " M $pin" ]]
git -C "$run/source" diff --exit-code --no-ext-diff --no-textconv "$revision" -- . ":(exclude)$pin"

CGO_ENABLED=0 go build -mod=readonly -trimpath -buildvcs=true -o "$run/baseline/devcorator" ./cmd/devcorator
(
  cd "$run/source"
  CGO_ENABLED=0 go build -mod=readonly -trimpath -buildvcs=true -o "$run/candidate/devcorator" ./cmd/devcorator
)
go version -m "$run/baseline/devcorator" "$run/candidate/devcorator" > "$run/build-identities.txt"
sha256sum "$run/baseline/devcorator" "$run/candidate/devcorator" > "$run/devcorator.sha256"

# Prove shipped admission independently of the candidate executable and any engine action.
mkdir "$run/admission-config" "$run/admission-docker"
admission_exit=0
env "PATH=$(dirname "$selected"):$PATH" "XDG_CONFIG_HOME=$run/admission-config" "DOCKER_CONFIG=$run/admission-docker" \
  "$run/baseline/devcorator" read-configuration > "$run/admission.stdout" 2> "$run/admission.stderr" || admission_exit=$?
printf '%s\n' "$admission_exit" > "$run/admission.exit"
[[ "$admission_exit" == 1 && ! -s "$run/admission.stdout" ]]
grep -F "required @devcontainers/cli $baseline" "$run/admission.stderr"
grep -F "$candidate" "$run/admission.stderr"

[[ $(type -P devcontainer) == "$ordinary" && $("$ordinary" --version) == "$baseline" ]]
sha256sum -c "$run/baseline-cli.sha256"
[[ $(git rev-parse HEAD) == "$revision" && -z $(git status --porcelain=v1 --untracked-files=all) ]]
