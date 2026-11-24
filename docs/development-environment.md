# Go development environment

Use the real host Dev Container CLI with local Linux/WSL amd64 and rootless Podman.
This is a trusted development environment, **not a sandbox**.

## Prerequisites and usage

The host needs `devcontainer`, Podman with an active rootless Unix socket, Bash,
jq and ordinary Linux utilities. Verification also needs OpenSSL and curl; the
focused environment bootstrap uses host ShellCheck. The canonical development lab owns
Go, Feature packaging/publication and the remaining check tooling. Host Go and
OpenCode are not required. Configure the user socket outside this repository if needed;
see [Podman's service guide][service]. No helper installs packages, starts host
services, or changes permissions.

From the checkout on the host:

```bash
set -e
cd "$(pwd -P)"
source .devcontainer/host/setup.sh
export DEV_PODMAN_EVENTS_SINCE
DEV_PODMAN_EVENTS_SINCE=$(date -u +%FT%TZ)
provider=(--workspace-folder "$PWD"
  --docker-path "$PWD/.devcontainer/host/startup-podman.sh"
  --docker-compose-path /usr/bin/false)

mkdir -p tests/output
devcontainer up "${provider[@]}" > tests/output/session-up.json
lab=$(jq -er '.containerId' tests/output/session-up.json)
devcontainer exec "${provider[@]}" --container-id "$lab" bash
```

The host-only setup helper exports the caller's UID/GID and socket selection and
checks the rootless connection and provisions recognized Go cache volumes. To select a different
**local, user-owned** Unix
socket, export `DEV_PODMAN_SOCKET` before sourcing it. Save the `containerId` from
`up` for entry and shutdown. The host provider replays native startup events from
the launch timestamp so a fast start is not missed. Exact-ID entry avoids selecting
an unrelated lab when several containers share workspace labels. Rebuild/recreate
after changing host identity; never remove an existing container without ownership.

The host provider delegates to Podman. For an event subscription without an explicit
`--since` or `--until`, both it and the installed socket client add a `--since` bound
from `DEV_PODMAN_EVENTS_SINCE` when supplied, or from invocation time otherwise.
This retains real events emitted while Podman opens the stream, so
the CLI does not miss a fast container start. Filters and explicit query bounds pass
through unchanged; no readiness event is synthesized.

The root `Containerfile` owns the shared `build-base` and tool-equipped
`development` stages; `.devcontainer/devcontainer.json` selects the latter. Image
and tool pins live in that source, except the Dev Container CLI baseline: installation and
the source-independent native executable consume
`components/profiles/internal/core/devcontainer-cli-version.txt`. RPM repositories are rolling,
so rebuilds are not promised bit-identical. The root `.containerignore` allows
only the build definition, installed probes and application source/module inputs;
tests, examples, output, Git state and credentials are not image inputs. The separate
`build` and `runtime` targets are described in [application architecture](architecture.md).
Keep secrets outside the build context.

After required readiness checks, the development-start hook makes one optional
three-second-bounded lookup against the official npm registry's
`@devcontainers/cli` latest metadata. A strictly newer stable version produces an
availability notice showing the pin and available version, never an installation
or supported-version change. Offline, timeout, rate-limit, redirect, oversized or
malformed responses are silent and do not defeat readiness. A locked per-user
cache marker binds attempts to PID 1's kernel start time and host boot identity:
replaying hooks or entering the same running lab does not repeat the lookup; an
actual restart permits one new attempt. Unwritable cache state skips the notice.
Product commands never perform this lookup.

## Socket and workspace constraints

By default, the checkout, user socket and two Go cache volumes are mounted. The checkout must use the **same
canonical absolute path** on the physical host and inside the development container: the host
engine resolves sibling bind sources. Do not move it during a session or substitute
a `/workspaces` alias. Remote hosts, Docker, Compose, and other platforms are not
covered by this setup.

The image user matches the host UID/GID, with writable `HOME=/home/nonroot` and
Podman `keep-id`; automatic UID rewriting is deliberately disabled. The installed
`dev-podman` client connects to the mounted rootless socket; no nested engine runs.

Socket API access grants **host-user-equivalent authority**, including arbitrary
host mounts and execution. A read-only socket mount does not make the API read-only.
Use only trusted code and extensions. Nonroot/no-new-privileges do not contain that
authority. The development container's per-container SELinux label exception does not change host
policy or relabel the socket. Never use privileged/rootful containers, TCP listeners,
or permission broadening as a workaround.

## Persistent Go caches

Source the host setup helper before launching. It creates or recognizes two host-local
named Podman volumes shared read-write by trusted consumers of the same rootless
engine/account:

- `devcorator-go-modules` mounts at `/home/nonroot/go/pkg/mod`, explicitly selected by
  `GOMODCACHE`.
- `devcorator-go-build-v1` mounts at `/home/nonroot/.cache/go-build`, explicitly selected
  by `GOCACHE` for build and test artifacts.

The helper records the host UID/GID, keep-id mapping and cache kind in volume labels.
It locks each volume's root for first-use initialization, initializes only an empty
recognized root with mode `0700`, and checks later access without repairing permissions.
Unrecognized volumes, conflicting mappings and invalid initialization fail closed;
inspect them rather than adopting or deleting existing contents. Readiness requires the
actual mounted paths to be writable. Skipping setup must not be treated as local-cache reuse.

These caches are not trust boundaries. Consumers must have compatible UID/GID and user
namespaces. Different Go versions or targets alone do not need separate volumes; Go keys
its cached artifacts. Incompatible external cgo/system libraries need a distinct build-cache
namespace or explicit safe isolation **before use**. This setup does not determine that
compatibility automatically.

Only cache subdirectories are shared: downloaded module source and cache metadata in
GOMODCACHE are shared. Home, the rest of GOPATH (including `bin`), GOBIN, workspace
source, workspace `go.mod`/`go.sum` and credentials remain private to each consumer/workspace.
Image-installed tools such as `/usr/local/bin/gopls` are not masked. Normal cooperating
Go dependency/build/test operations may overlap. Do not recursively chown, chmod or
relabel caches, use ownership-changing mount options, or make them world-writable.
The existing per-container SELinux label policy is retained; no private relabel is needed.

Retain both volumes when stopping/removing a development container or cleaning its
workspace. Whole-cache removal, `go clean -cache` and `go clean -modcache` require all
consumers to be stopped first. Coordinate any maintenance across the engine/account;
never prune unrelated volumes. Runtime mounts do not enter Containerfile builds, and
neither production build/runtime behavior nor image-build caches use these volumes.

## Sharing one existing coordination file

When trusted host and lab operations need advisory file locking, bind only the
existing regular file, read-only, to `/run/dev-coordination.lock`. On the supported
local Linux filesystem, `flock` can take an exclusive lock on a read-only descriptor;
the lab does not need file-write access or access to the containing directory.
Every participant must use the same object and release its lock after the protected
operation. Do not delete or replace the file while participants use it. This is
cooperative scheduling, not an isolation boundary for code with engine authority.

Supply the concrete file externally. From the canonical checkout on the host,
after sourcing setup and defining `provider` as above:

```bash
export DEV_COORDINATION_FILE=/absolute/path/to/existing-file
test -f "$DEV_COORDINATION_FILE"
test ! -L "$DEV_COORDINATION_FILE"
coordination=$(realpath -e "$DEV_COORDINATION_FILE")
session=$(mktemp -d "$PWD/tests/output/coordination-session.XXXXXX")
owner=$(basename "$session")
jq --arg file "$coordination" --arg name "$owner" \
  '.mounts += ["source="+$file+",target=/run/dev-coordination.lock,type=bind,readonly"] |
   .runArgs += ["--name="+$name]' \
  .devcontainer/devcontainer.json > "$session/lab-config.json"
labels=(--id-label "devcontainer.local_folder=$PWD" --id-label "devcorator.session=$owner")
config=(--config "$PWD/.devcontainer/devcontainer.json"
  --override-config "$session/lab-config.json")

exec 9< "$coordination"
flock -n 9
DEV_PODMAN_EVENTS_SINCE=$(date -u +%FT%TZ)
devcontainer up "${provider[@]}" "${config[@]}" "${labels[@]}" > "$session/up.json" 9<&-
flock -u 9
lab=$(jq -er '.containerId' "$session/up.json")
devcontainer exec "${provider[@]}" "${config[@]}" --container-id "$lab" bash
```

Run the example in Bash with `set -e` so a failed validation, acquisition or launch
stops the sequence. Paths containing commas or newlines cannot use this mount
syntax. The override is a complete copy of the canonical configuration plus a
single file mount and unique name, not a replacement development definition.
Retain it with the session ID for entry and shutdown; regenerate it after canonical
configuration changes. No parent directory or extra socket is mounted.

Inside the lab, protect an individual operation without creating or truncating
the file:

```bash
exec 9< /run/dev-coordination.lock
flock -n 9
# Run the protected operation here; contention means defer it, not bypass the lock.
flock -u 9
exec 9<&-
```

The focused host verifier exercises this route with a unique lab, checks exact
entry/user/toolchain/mount identity, and proves refusal in both directions followed
by successful reacquisition. It opens but never creates the supplied file and
waits at most 60 seconds for its initial environment build/start slot. The actual
contention probes always acquire nonblockingly:

```bash
DEV_COORDINATION_FILE=/absolute/path/to/existing-file \
  bash .devcontainer/tests/host/verify-coordination.sh
```

It stops and retains only its own new development subject, including on catchable
failure. Logs, the effective configuration and exact subject ID remain under
`tests/output/`. An occupied slot rejects startup after that bounded scheduling
wait without touching another participant. This check does not run product or sibling tests.
Another participant can also win an acquisition between the release checks; exit
73 means defer verification and retry when the slot is available, not bypass it.

## Verification and troubleshooting

For independent bootstrap followed by a published profile, readiness checks and
exact-ID entry into this project's customized development environment, use
[the project development entry route](project-development-entry.md). Native reuse
alone does not establish installed profile readiness.

On the **physical host**, run the host-only bootstrap:

```bash
bash .devcontainer/tests/host/verify.sh
```

It checks shell/JSON inputs and launches through direct host `devcontainer up` and
`exec`. This development container is the outer environment defined in `CONTEXT.md`;
the scripts call it the development lab to distinguish it from target siblings.
Inside it, the verifier explicitly runs
`go test -count=1 -v ./.devcontainer/tests` (Go's `./...` skips dot directories).
The Go suite checks tools, compiles/runs a temporary fixture, and uses the installed
CLI to build/start/execute a uniquely owned sibling. It correlates the host engine's
ID and canonical mount with fresh workspace content and tests missing socket failure.
The host also tests inaccessible-socket rejection and verifies final shutdown.
Do not run container-scoped probes or Go tests on the host.

For focused shared-cache verification, run
`bash .devcontainer/tests/host/verify-go-caches.sh` on the host. It launches two
canonical development consumers with distinct synthetic workspaces, observes both
Go tests active before releasing them, checks missing/read-only cache rejection,
and recreates one consumer to verify retained module and build artifacts. It also
checks private installed-bin/home state, populated setup reuse and sentinel safety.
The verifier stops and retains its final development subjects; it removes only its
owned replacement predecessor, access probes and disposable sentinel. Raw records
remain under `tests/output/`. Serialize the entire campaign with other expensive
verification using the same existing coordination file when one is in use.

To verify first-use provisioning without resetting persistent caches, select the image
ID of a previously built canonical development container with `TEST_CACHE_IMAGE` and
run `bash .devcontainer/tests/host/verify-go-cache-setup.sh`. It uses explicit disposable
volume names through the same host provisioning helper, tests unrecognized-volume
refusal without mutation, overlaps two fresh setup calls, and proves nonroot Go access
before removing only its own temporary probe and volumes. The canonical setup always
uses the two persistent default names.

Run expensive builds serially after checking current host capacity (`free -h`,
`df -h`, `podman stats --no-stream`). Build/runtime limits are authoritative in
the configuration, not capacity reservations. Allow room for both development lab and sibling
alongside other workers; never stop unrelated containers to obtain capacity.

Ignored `tests/output/environment.*` holds logs and fixtures. On failure inspect
`lab-up.log` and the sibling build log there. For socket errors check the selected
user service, socket owner/mode, and UID mapping; **do not chmod the socket**. A
missing CLI is a host prerequisite, not a reason to install it inside a launcher.

## Scoped cleanup

The verifier removes only its labelled disposable sibling/image and sentinel after
proving preservation. It stops and retains the development-lab subject, including
on catchable failure, and prints exact IDs. Shared images/caches remain untouched.
For ordinary sessions, stop the saved exact ID from the host:

```bash
podman --remote --url "unix://$DEV_PODMAN_SOCKET" stop <container-id>
podman --remote --url "unix://$DEV_PODMAN_SOCKET" inspect <container-id>
```

Remove only inspected, owned stopped containers and specific generated output you
no longer need. Retain reusable images/caches; never use global prune or broad
name-based deletion.

[service]: https://docs.podman.io/en/latest/markdown/podman-system-service.1.html
