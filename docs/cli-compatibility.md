# Verify an isolated Dev Container CLI candidate

Run this comparison to gather compatibility evidence, not to select or promote a
supported version. Devcorator admits only the version in
`components/overlayprofiles/internal/core/devcontainer-cli-version.txt`. Its
installation and development-start notice use that same pin and remain unchanged.

## Prepare both subjects

Use a clean, committed checkout in the canonical [development lab](development-environment.md).
Launch from the host with its ordinary Dev Container CLI and rootless Podman socket.
Save the lab's exact ID, verify the same-path workspace and socket mapping, and
enter by exact ID. The host CLI is not either test subject.

From the checkout inside that lab, select the exact expected versions independently of
any `--version` output. This example compares `0.90.0` with `0.91.0`:

```bash
set -euo pipefail
baseline=0.90.0
candidate=0.91.0
mkdir -p tests/output
run=$(mktemp -d "$PWD/tests/output/cli-comparison.XXXXXX")
bash tests/cli-compatibility/prepare.sh "$run" "$baseline" "$candidate"
bash tests/container-checks.sh
printf 'Prepared output: %s\n' "$run"
```

Preparation installs only the exact candidate under `$run/tools`. It records
npm's reported version and `dist.integrity`, verifies them against the npm
lockfile, and retains hashes of both CLI bundles, the lockfile and the two
Devcorator binaries. Both binaries use the same commit and build flags. The
candidate is built from a complete disposable checkout, including `internal/` and
`go.sum`; the only source delta is its embedded test-only admission pin. The
shipped executable is separately run with the candidate to prove the version
rejection. Neither the lab's ordinary CLI nor the primary checkout is changed.

## Compare native behavior, payload and lifecycle

From the host, use the absolute prepared output path printed above. Use the
existing [coordination file](development-environment.md#sharing-one-existing-coordination-file).
Run each campaign separately so a failure does not hide the other version's
result. Use Bash and keep the host CLI on its ordinary `PATH`:

```bash
: "${DEV_COORDINATION_FILE:?Select the existing shared coordination file}"
: "${PREPARED_OUTPUT:?Select the prepared absolute output directory}"
mode=baseline
expected=0.90.0
# For the other campaign use mode=candidate and expected=0.91.0.
(
  set -euo pipefail
  [[ -f "$DEV_COORDINATION_FILE" && ! -L "$DEV_COORDINATION_FILE" ]]
  exec 9< "$DEV_COORDINATION_FILE"
  flock -w 60 -E 73 9
  env -u DEV_COORDINATION_FILE bash tests/publication/host/with-registry.sh \
    bash tests/cli-compatibility/campaign.sh "$PREPARED_OUTPUT" "$mode" "$expected" 9<&-
)
```

The fixture starts an owned HTTPS registry, gives the lab generated trust and
isolated auth configuration, and enters it by exact ID. The host holds the lock
through startup, all child work and cleanup; the child must not take it again.
Exit 73 means defer rather than bypassing coordination.

The lab driver runs the focused native options, profile application,
workspace lifecycle, Feature, publication and assembled-profile checks. It uses
the selected CLI only in test child processes, retains separate streams and
outcomes, and verifies the recorded source and shared scratch-tag binding after
each group. In particular:

- Compare `read-configuration`, `build`, `up` and `exec`, including exact
  argument boundaries, candidate global `--docker-arg` order and failed managed
  `up` diagnostics.
- Resolve and install the same synthetic Feature after restarting its HTTPS
  registry on the same filesystem-backed volume, without republishing.
- Exercise overlay startup, restart and reuse, and the workspace lifecycle
  driver's disposable `run --rm`. Assert installed content, exact target
  identities, preserved inputs and scoped cleanup.

## Compare the standalone registry client

Run the shared-loopback standalone client as a separate fixture for each
version. Again hold the existing coordination file on the host through fixture
cleanup. Pass an empty prefix for the baseline:

```bash
expected=0.90.0
prefix=
# For the candidate: expected=0.91.0; prefix=$PREPARED_OUTPUT/tools
(
  set -euo pipefail
  [[ -f "$DEV_COORDINATION_FILE" && ! -L "$DEV_COORDINATION_FILE" ]]
  exec 9< "$DEV_COORDINATION_FILE"
  flock -w 60 -E 73 9
  DEV_TEST_CLI_VERSION="$expected" DEV_TEST_CLI_PREFIX="$prefix" \
    DEV_TEST_ISOLATE_FEATURE_TAG=1 bash tests/registry/verify.sh client 9<&-
)
```

Only the in-lab client gets the candidate executable. The explicit test setting
allows the fixture's scoped Podman provider to use a run-owned Feature scratch
tag when the CLI's default shared alias already exists. The ordinary guard
still refuses an existing shared alias without that setting. Neither path
overwrites or removes the shared alias. The client verifies the manifest digest
and installed files across replacement server IDs using the same owned volume.

## Record and dispose

Keep each run's revision, executable and dependency identities, check outcomes,
streams, fixture IDs, digests, installed bytes and cleanup observations separate
by version. Record incompatible behavior and unverified seams explicitly. A
successful test-only candidate build does not change shipped admission.

The registry host drivers stop and retain their owned labs. Stop the
preparation lab by its saved exact ID from the host after dependent targets are
cleaned up, then verify its stopped state. Remove only verified disposable
resources; preserve unrelated targets, images and caches. Do not export dummy
auth payloads, TLS private keys or other sensitive configuration into evidence.
