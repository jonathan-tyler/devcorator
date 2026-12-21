# Verify an isolated Dev Container CLI candidate

Use the tested version for the supported baseline. Ordinary builds, test
environments and the development-start notice use the pin in
`components/overlayprofiles/internal/core/devcontainer-cli-version.txt`.

If another installed version answers the version probe, the release executable
warns once on stderr, waits three seconds and delegates without prompting or
upgrading. Other versions are best effort, not officially supported. A failed
or unrecognizable version probe stops the operation with installation guidance.

Verify the latest stable Dev Container CLI before each release using this
isolated comparison. The comparison gathers evidence; it does not select or
promote a supported version.

## Prepare both subjects

Use a clean, committed checkout in the canonical [development lab](development-environment.md).
Launch from the host with its ordinary Dev Container CLI and rootless Podman socket.
Save the lab's exact ID, verify the same-path workspace and socket mapping, and
enter by exact ID. The host CLI is not either test subject. Hold the existing
host coordination lock through preparation and the canonical baseline checks.

From the checkout inside that lab, select the exact expected versions independently of
any `--version` output. Set `CLI_CANDIDATE` to a different, exact stable version:

```bash
set -euo pipefail
baseline=$(<components/overlayprofiles/internal/core/devcontainer-cli-version.txt)
candidate=${CLI_CANDIDATE:?Set an exact candidate version}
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
`go.sum`; the only source delta is its embedded test-only pin for parity checks. Neither
the lab's ordinary CLI nor the primary checkout is changed.

## Verify candidate selection without starting a target

From the same lab and with the host still holding the coordination lock, run:

```bash
probe=$(mktemp -d "$PWD/tests/output/cli-probe.XXXXXX")
owner=${probe##*/}
FEATURE_OUTPUT="$probe" FEATURE_OWNER="${owner,,}" \
  bash tests/cli-compatibility/campaign.sh "$run" candidate "$candidate" probe
```

The probe reads a synthetic configuration directly with the selected native CLI
and through the disposable Devcorator binary. It requires matching JSON output,
the expected native version, and a real delegated `read-configuration` call.
For an untested CLI it repeats the read with the ordinary Devcorator binary
and requires one version warning and the same delegated arguments and output.
The native read queries Podman for existing
containers; it does not start a target, build an image, or use a registry.
Read the streams and invocation traces in `$probe/selection-probe/` and the
driver status in `$probe/verification.txt`. This proves the selection
procedure, not compatibility across commands.

## Run one compatibility group

From the host, use the absolute prepared output path printed above. Use the
existing [coordination file](development-environment.md#sharing-one-existing-coordination-file).
Run each group separately for each version so a failure does not hide another
result. Use Bash and keep the host CLI on its ordinary `PATH`. This example uses
the HTTPS fixture, which is required by the publication and published-profile groups:

```bash
: "${DEV_COORDINATION_FILE:?Select the existing shared coordination file}"
: "${PREPARED_OUTPUT:?Select the prepared absolute output directory}"
mode=baseline
expected=$(<components/overlayprofiles/internal/core/devcontainer-cli-version.txt)
group=publication
# For the candidate use mode=candidate and expected=$CLI_CANDIDATE.
(
  set -euo pipefail
  [[ -f "$DEV_COORDINATION_FILE" && ! -L "$DEV_COORDINATION_FILE" ]]
  exec 9< "$DEV_COORDINATION_FILE"
  flock -w 60 -E 73 9
  env -u DEV_COORDINATION_FILE bash tests/publication/host/with-registry.sh \
    bash tests/cli-compatibility/campaign.sh "$PREPARED_OUTPUT" "$mode" "$expected" "$group" 9<&-
)
```

The fixture starts an owned HTTPS registry, gives the lab generated trust and
isolated auth configuration, and enters it by exact ID. The host holds the lock
through startup, all child work and cleanup; the child must not take it again.
Exit 73 means defer rather than bypassing coordination.

The driver applies the selected CLI only to the test child and records its
command, exit, timing, revision, worktree status, and the shared scratch tag's
identity and aliases. Each invocation requires a new owned output directory.

Run the focused groups without the longer campaigns:

- `options`: Compare native `read-configuration`, `build`, `up` and `exec`,
  including exact child arguments, candidate `--docker-arg` order and failed
  managed `up` diagnostics.
- `publication`: Resolve and install the same synthetic Feature after restarting
  its HTTPS registry on the same filesystem volume without republishing.
- `local-profile`: Publish a greeting for this run, install it alongside local
  Features, and verify the payload in target hooks and after startup.
- `assembled-profile`: Publish and install the two assembled Features and
  exercise restart, attach, and a failing required target hook.

Use the same invocation with `group=profile-application` and
`group=workspace-lifecycle` to record the long campaigns separately. Run
`features` and `agent-features` separately for native Feature checks.
Use `assembled-profile-full` to also exercise Feature updates, reuse, and auth.
This repeats the initial publication and lifecycle cases, which set up the
registry and target state required by the later cases.

## Compare the standalone registry client

Run the shared-loopback standalone client as a separate fixture for each
version. Again hold the existing coordination file on the host through fixture
cleanup. Pass an empty prefix for the baseline:

```bash
expected=$(<components/overlayprofiles/internal/core/devcontainer-cli-version.txt)
prefix=
# For the candidate: expected=$CLI_CANDIDATE; prefix=$PREPARED_OUTPUT/tools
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
successful test-only candidate run does not change the supported version.

The registry host drivers stop and retain their owned labs. Stop the
preparation lab by its saved exact ID from the host after dependent targets are
cleaned up, then verify its stopped state. Remove only verified disposable
resources; preserve unrelated targets, images and caches. Do not export dummy
auth payloads, TLS private keys or other sensitive configuration into evidence.
