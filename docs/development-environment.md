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
checks the rootless connection. To select a different **local, user-owned** Unix
socket, export `DEV_PODMAN_SOCKET` before sourcing it. Save the `containerId` from
`up` for entry and shutdown. The host provider replays native startup events from
the launch timestamp so a fast start is not missed. Exact-ID entry avoids selecting
an unrelated lab when several containers share workspace labels. Rebuild/recreate
after changing host identity; never remove an existing container without ownership.

The root `Containerfile` owns the shared `build-base` and tool-equipped
`development` stages; `.devcontainer/devcontainer.json` selects the latter. Image
and tool pins live in that source, not in this guide. RPM repositories are rolling,
so rebuilds are not promised bit-identical. The root `.containerignore` allows
only the build definition, installed probes and application source/module inputs;
tests, examples, output, Git state and credentials are not image inputs. The separate
`build` and `runtime` targets are described in [application architecture](architecture.md).
Keep secrets outside the build context.

## Socket and workspace constraints

The default environment mounts only the checkout and user socket. The checkout
must use the **same canonical absolute path** on the host and inside the outer environment: the host
engine resolves sibling bind sources. Do not move it during a session or substitute
a `/workspaces` alias. Remote hosts, Docker, Compose, and other platforms are not
covered by this setup.

The image user matches the host UID/GID, with writable `HOME=/home/nonroot` and
Podman `keep-id`; automatic UID rewriting is deliberately disabled. The installed
`dev-podman` client connects to the mounted rootless socket; no nested engine runs.

For event streams without an explicit `--since`, the client replays from the
subscription invocation's timestamp before opening the remote connection. This
keeps a fast sibling start visible even when the remote subscription opens late;
the Dev Container CLI still matches the real event's workspace and owner labels.
An explicit `--since` or `--since=...` is passed through unchanged.

Socket API access grants **host-user-equivalent authority**, including arbitrary
host mounts and execution. A read-only socket mount does not make the API read-only.
Use only trusted code and extensions. Nonroot/no-new-privileges do not contain that
authority. The development container's per-container SELinux label exception does not change host
policy or relabel the socket. Never use privileged/rootful containers, TCP listeners,
or permission broadening as a workaround.

## Named profile workspaces

Use `.devcontainer/profile-authoring/devcontainer.json` to edit selected host
configuration, or `.devcontainer/profile-verification/devcontainer.json` to inspect
it through a read-only data mount. Both reuse the default development image,
tools, identity mapping, resource limits, readiness check and rootless socket.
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

The selected root, including `config.jsonc` and sibling `profiles/`, is mounted at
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

Inside authoring, `just profile-setup` delegates to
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
PROFILE_BINARY="$PWD/tests/output/devcorator" bash tests/agent-profile/exercise.sh
```

`just devcontainer profile-check "$proof" "$binary"` is the same operation. It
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
