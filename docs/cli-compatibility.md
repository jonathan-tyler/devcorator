# Verify an isolated Dev Container CLI candidate

Use this procedure to collect technical compatibility evidence, not to approve a
release or select a supported version. The supported baseline is owned by
`components/overlayprofiles/internal/core/devcontainer-cli-version.txt`; every delegated operation
rejects every other installed version. Help and registry management remain independent.
The development-start notice only reports
availability. Neither operation upgrades dependencies.

## Prepare and identify the run

Use a new exclusively owned directory under `tests/output/` in the canonical
[development environment](development-environment.md). Run builds, npm installation,
Go checks, Feature packaging/publication and product `up` inside that lab, entered
through the saved exact container ID. Retain the canonical configuration plus any
documented isolated-registry/coordination override. Serialize heavy operations with
the existing host scheduling file; never create or replace that file. Preserve
resource limits, the canonical workspace path and the rootless socket binding.

Record the source revision and clean status, exact npm candidate version and
registry integrity (`dist.integrity`), Node/npm/Go/Podman versions, host and lab CLI
paths/versions, lab ID/image/mounts/user/caps, target IDs and every command/outcome.
Keep baseline and candidate outputs separate. Use synthetic payloads and generated
dummy auth only; never use operational registries or developer credentials.

Inside the lab, select an explicit stable `MAJOR.MINOR.PATCH`, not `latest` or a range:

```bash
set -euo pipefail
: "${CLI_CANDIDATE:?Set an exact candidate version}"
[[ "$CLI_CANDIDATE" =~ ^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$ ]]
run=$(mktemp -d "$PWD/tests/output/cli-candidate.XXXXXX")
npm view "@devcontainers/cli@$CLI_CANDIDATE" version dist.integrity \
  --json --registry=https://registry.npmjs.org > "$run/npm-identity.json"
npm install --prefix "$run/tools" --ignore-scripts --no-audit --no-fund \
  --registry=https://registry.npmjs.org "@devcontainers/cli@$CLI_CANDIDATE"
export PATH="$run/tools/node_modules/.bin:$PATH"
[[ $(devcontainer --version) == "$CLI_CANDIDATE" ]]
command -v devcontainer
```

Retain the generated npm lockfile and identity output. This is an isolated prefix,
not a global install or change to the canonical development image. Do not rewrite
the supported pin to silence a failed admission or a failing compatibility check.

## Exercise real seams

First run the supported baseline's `bash tests/container-checks.sh` in the ordinary
lab environment. Run `go test -count=1 -v ./.devcontainer/tests` with
`DEV_TEST_OUTPUT`, `DEV_TEST_OWNER` and `DEV_TEST_BASE_IMAGE` supplied as documented
by `.devcontainer/tests/host/verify.sh`; the full host entrypoint also verifies
startup, socket safety and sibling cleanup. Rebuild/start changed startup inputs;
an older running lab is not proof of the changed environment.

For each candidate, run the actual existing Feature and OCI publication seams.
The [disposable HTTPS registry fixture](feature-publication.md) accepts a child
command inside its exact-ID lab. Pass the exact candidate version to that child,
install it in an isolated prefix as above, then run:

```bash
bash tests/features/verify.sh
bash tests/agent-features/verify.sh
bash tests/publication/exercise.sh
```

The fixture supplies `FEATURE_OUTPUT`, `FEATURE_OWNER`, `FEATURE_REGISTRY`,
`FEATURE_CA` and process-local trust. Its host entrypoint is
`bash tests/publication/host/with-registry.sh <child-command> [args...]`.
Use an existing coordination file via `DEV_COORDINATION_FILE`; each engine-backed
child operation must hold that same file's lock. Do not hold a host lock while a
child tries to acquire it. Exit 73 means defer, not bypass coordination. No
product registry command is implied by these authoring checks.

Production admission must reject a nonbaseline candidate. To investigate profile
compatibility beyond that intentional rejection, build a **test-only executable**
from a disposable source copy inside the lab:

```bash
mkdir "$run/source"
cp -R go.mod components cmd registry "$run/source/"
printf '%s\n' "$CLI_CANDIDATE" \
  > "$run/source/components/overlayprofiles/internal/core/devcontainer-cli-version.txt"
(cd "$run/source" && CGO_ENABLED=0 go build -trimpath -o "$run/devcorator" ./cmd/devcorator)
OVERLAY_PROFILE_BINARY="$run/devcorator" OVERLAY_PROFILE_PROOF_DIR="$run/local-profile" \
  bash tests/profile-runtime/exercise.sh
```

Record this executable's hash and test-only baseline separately from the delivered
native executable. The check proves real local Feature installation, initialization,
fresh creation/reuse/restart and unchanged sources. In the registry fixture, also
run `NATIVE_CHECK_BINARY="$run/devcorator" bash tests/assembled-agent/exercise.sh`
to exercise the existing OCI profile, lifecycle, dummy-auth and update/cache seams.
It requires the artifacts produced by the preceding Feature/publication checks.
Capture failures and retained effective state; never treat an unsupported candidate
as approved merely because some seams pass.

## Disposition and cleanup

Compare immutable source/binary/image/Feature/lockfile identities, intended lifecycle
recurrence, payload bytes, source preservation and exact-ID cleanup with baseline
results. Record skipped seams and upstream-access failures explicitly. A future
release still needs compatibility decisions and complete relevant evidence; this
procedure cannot waive unresolved incompatibilities.

Remove only the run's inspected disposable targets, registry resources and temporary
test-only material. Stop and retain owned development labs after dependent targets
are cleaned up; preserve shared images/cache and unrelated subjects. Check final
states by exact ID from the host. Restore ordinary `PATH` by ending the candidate
shell. No supported-pin rewrite, global trust/service/package change, integration,
remote publication or release is part of this procedure.
