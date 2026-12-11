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
`components/overlayprofiles/internal/core/devcontainer-cli-version.txt`. The development
image uses a checksum-verified upstream Node.js 22 distribution and its bundled npm.
The RPM Node.js 22 and 24 builds tested in this lab crashed during the admitted CLI's
`read-configuration`. This does not change the host CLI or Node.js installation.
RPM repositories are rolling, so rebuilds are not promised bit-identical.
The root `.containerignore` allows only the build definition, installed probes and
application source/module inputs;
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

## Compile the application

From the default Dev Container, provision the modules separately from compilation.
Use the source revision and version you intend to build:

```bash
go mod download all
mkdir -p tests/output
bash build/compile.sh tests/output/devcorator "$version" "$revision"
```

`compile.sh` takes a new executable path, a version and a full commit ID. The
output path is relative to the caller. Compilation uses the checked-in module
inputs, the installed Go compiler on `PATH` and its populated module cache.
It needs no network, Git checkout or container engine. From an extracted source
archive, pass the original commit ID. Compilation targets static Linux/amd64.

The Containerfile calls the same script. Set both `DEVCORATOR_VERSION` and
`DEVCORATOR_REVISION` build arguments for a versioned build. Without overrides,
the Containerfile explicitly supplies `0.0.0-dev` and `unversioned` for local use.
The version and revision describe the build; they do not change CLI behavior.

## Verify application delivery

From a clean checkout on the host, run the same workload as the GitHub workflow
for pushes to `main`. Use a new output name on each run:

```bash
bash .devcontainer/host/verify-delivery.sh "$(git rev-parse HEAD)" delivery.local
```

The runner starts the default Dev Container, checks formatting and static analysis,
runs unit tests, builds and smokes the binary, then checks the two Feature cache
routes and the runtime image. It stops its development
container and retains the stopped subject and reusable caches.

Find logs and cache observations under `tests/output/delivery.local/`. Only a
full passing workload produces `artifact/`, with the Linux/amd64 executable,
`SHA256SUMS` and `build-info.txt`. GitHub uploads that bundle only after the
verification step succeeds, including lab shutdown. This is a CI artifact, not
a release or a version tag. Use `bash tests/delivery/verify.sh static`,
`bash tests/delivery/verify.sh unit`, or
`bash tests/delivery/verify.sh binary tests/output/binary "$(git rev-parse HEAD)"`
inside the default Dev Container for focused engine-free checks. These do not
produce an upload-eligible result.

## Package a source-based release candidate

In the default Dev Container, run this from a checkout with the modules for the
selected commit already downloaded:

```bash
bash build/release.sh tests/output/release "$version" "$revision" /usr/share/licenses/golang
(cd tests/output/release && sha256sum -c SHA256SUMS)
```

The release script takes a new directory and builds from the exported commit,
not from working-tree edits. Supply the directory containing `LICENSE` and
`PATENTS` from the selected compiler package. It may differ from `GOROOT`.

The script writes a source archive, a Linux/amd64 executable archive and
`SHA256SUMS`. The executable archive contains license and notice files and
`build-info.txt`, which links the version, commit, compiler, target, source
archive hash and executable hash. The `work/` subdirectory retains the exported
source and staging files for inspection; it is not a release artifact.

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

## Named profile workspaces

Use `.devcontainer/profile-authoring/devcontainer.json` to edit selected host
configuration, or `.devcontainer/profile-verification/devcontainer.json` to inspect
it through a read-only data mount. Both reuse the default development image,
tools, identity mapping, resource limits and rootless socket. They mount the same
Go caches with explicit settings to satisfy the common readiness check.
The default configuration does not need a personal configuration directory.

Select the data directory **on the host before launching**. The host-only selector
uses `DEV_CONFIG_SOURCE` when supplied, otherwise `$XDG_CONFIG_HOME/devcorator`,
falling back to `$HOME/.config/devcorator`. An explicit argument overrides these
choices. It must name an existing, readable absolute directory; spaces are supported,
but commas and newlines are not supported in bind sources. Selection canonicalizes
the path and never creates a missing directory. The named configurations repeat
validation before container creation; an unset selection or missing source fails
with instructions instead of silently creating a host directory.

```bash
source .devcontainer/host/setup.sh
source .devcontainer/setup-profile-host.sh "/absolute/path/selected configuration"
config="$PWD/.devcontainer/profile-authoring/devcontainer.json"
export DEV_PODMAN_EVENTS_SINCE=$(date -u +%FT%TZ)
provider=(--workspace-folder "$PWD" --config "$config"
  --docker-path "$PWD/.devcontainer/host/startup-podman.sh"
  --docker-compose-path /usr/bin/false)
devcontainer up "${provider[@]}" > tests/output/profile-session-up.json
lab=$(jq -er '.containerId' tests/output/profile-session-up.json)
devcontainer exec "${provider[@]}" --container-id "$lab" bash
```

For verification, change `config` to the verification definition and use it for
both `up` and `exec`. Keep the selected source stable for the session and recreate
the subject to change it. Save each returned container ID for exact-ID shutdown.

The selected root, including `config.jsonc` and sibling `overlay-profiles/`, is mounted at
`/home/nonroot/.config/devcorator` with `XDG_CONFIG_HOME=/home/nonroot/.config`.
Mounting the whole selected root preserves profile-relative resources. Authoring
writes there change the host source; verification writes through that mount fail.
Neither mode copies configuration into its image, discovers or applies profiles,
installs their Features, or renders their dotfiles into the worker's home. No
broader home or dotfiles tree is mounted. The checkout remains writable in both
modes, so keep verification inputs outside it when alternate writable access is
undesirable.

### Task entry points and direct checks

The root `justfile` is an optional in-container task interface. Install `just`
separately if desired; none of the maintained operations requires it. Runtime and
Dev Container CLI commands live in the referenced `devcontainer.just` module.

On the host, `just devcontainer authoring "/absolute/selected configuration"` and
`just devcontainer verification "/absolute/selected configuration"` launch the
named environments. Their direct equivalents are:

```bash
bash .devcontainer/host/profile.sh up authoring "/absolute/selected configuration"
bash .devcontainer/host/profile.sh up verification "/absolute/selected configuration"
```

Save the returned full `containerId`. Enter it with
`just devcontainer enter authoring "$lab"` (or `verification`), directly equivalent
to `bash .devcontainer/host/profile.sh enter authoring "$lab"`. Entry verifies the
checkout and configuration labels before using the exact ID. These launch commands
use the canonical build by default. Both launch recipes accept an optional second
path to a complete CLI override configuration (the direct helper accepts a fourth
argument), e.g., the coordination-file override above. Keep named security, user
and mount properties intact when supplying one.
Stop and retain owned labs from the host as described under scoped cleanup.

Inside authoring, `just overlay-profile-setup` delegates to
`bash examples/profiles/agent/setup.sh /home/nonroot/.config/devcorator`. It seeds
missing synthetic resources without replacing existing settings or conflicts.
Use synthetic input, not personal settings or authentication, for automated proof.
Inside either compatible development environment:

```bash
# Direct equivalents of just test and just build.
go test -count=1 ./tests/agent-profile/...
mkdir -p tests/output
go build -o tests/output/devcorator ./cmd/devcorator
CGO_ENABLED=0 go build -o tests/output/agent-capabilities ./tests/agent-profile/capabilities
```

Inside verification, after building the CLI and selecting an unused absolute proof
directory under this checkout's `tests/output/`, run:

```bash
AGENT_CONFIG_ROOT=/home/nonroot/.config/devcorator \
AGENT_PROOF_DIR="$PWD/tests/output/devcorator-agent-proof-unique" \
OVERLAY_PROFILE_BINARY="$PWD/tests/output/devcorator" bash tests/agent-profile/exercise.sh
```

`just devcontainer overlay-profile-check "$proof" "$binary"` is the same operation. It
applies the mounted synthetic profile to a disposable sibling, runs the portable
checker there as `nonroot`, compares source/project hashes and removes only its
owned disposable resources. Serialize engine-heavy work and retain the emitted
IDs/logs; this operation does not shut down the development lab. Verification data
must already be populated; this operation never seeds or changes it.

For focused diagnosis in an already prepared disposable target, copy the compiled
checker into its workspace and run `./agent-capabilities -check all`, or select
`zsh`, `opencode`, `imagemagick`, `tesseract`, `git`, `delta`, `vim` or
`configuration`. The optional target-side recipe is
`just capabilities /absolute/path/agent-capabilities configuration`; the direct
binary needs neither Go nor `just`. Checks operate on real tools and temporary
data, not package-manager/install traces. Missing tools, failed assertions and
unknown/skipped check requests fail nonzero with the check name. `all` requires
every capability; a selected check proves only that capability. The configuration
oracle is the synthetic example's exact home-file bytes, modes and UID/GID.
These checks do not log in to a provider or prove usefulness with private settings.
The profile exercise also runs a separately compiled target test executable. To
repeat its negative cases without provisioning another target, compile it in the
development environment with `CGO_ENABLED=0 go test -c -tags=target -o
tests/output/capability-failures ./tests/agent-profile/capabilities`, copy it into
the disposable target and run `./capability-failures -test.v`. It proves missing
tools, execution/version failures and rejected rendered bytes/modes, restoring
target home-file bytes and modes afterward. Do not run this target-only suite in
the development lab or against personal home files.

**Read-only data is not read-only engine authority.** Both named environments have
the same approved rootless engine socket and host-user-equivalent API authority
as the default environment. They are trusted workspaces, not isolation boundaries
for untrusted agents; a process can use the engine to bypass filesystem restrictions.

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

For independent bootstrap followed by a published overlay profile, readiness checks and
exact-ID entry into this project's customized development environment, use
[the project development entry route](project-development-entry.md). Native reuse
alone does not establish installed overlay profile readiness.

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
The sibling checks also delay remote event subscription establishment to verify
startup completion, not merely that a container is running. Trace logs beside each
workspace retain the startup event and subsequent CLI progress.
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

For focused named-environment proof, supply a unique owner and run the host-only
verifier (serialize engine-heavy work with other users of the engine):

```bash
DEV_TEST_OWNER="devcorator-profile-proof-$(date +%s)-$$" bash .devcontainer/tests/host-profile-verify.sh
```

It creates only synthetic configuration under ignored `tests/output/profiles.*`,
tests explicit/XDG/fallback selection and missing-source launch rejection, then
builds/starts/enters both named configurations. Host observations assert mount
scope, access modes, UID/GID, security settings and limits; an authoring marker
and unchanged hashes after verification write refusal establish data behavior.
Unmounted image probes and worker checks establish that profile data is not baked
in or applied. Each invocation stops and retains its owned development subjects,
removes only disposable image probes and verifies sentinel/socket preservation.
Run with `--selection-only` for the inexpensive host source-selection checks without
launching containers. Run the default verifier separately for ordinary default and
sibling composition; the named verifier does not replace that coverage.

Run expensive builds serially after checking current host capacity (`free -h`,
`df -h`, `podman stats --no-stream`). Build/runtime limits are authoritative in
the configuration, not capacity reservations. Allow room for both development lab and sibling
alongside other workers; never stop unrelated containers to obtain capacity.

Ignored `tests/output/environment.*` holds logs and fixtures. On failure inspect
`lab-up.log` and the sibling build log there. For socket errors check the selected
user service, socket owner/mode, and UID mapping; **do not chmod the socket**. A
missing CLI is a host prerequisite, not a reason to install it inside a launcher.

The default verifier generates an invocation owner automatically; set a unique
`DEV_TEST_OWNER` to supply one explicitly, as required by the named verifier.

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
