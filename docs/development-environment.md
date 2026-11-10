# Go development environment

Use the real host Dev Container CLI with local Linux/WSL amd64 and rootless Podman.
This is a trusted development environment, **not a sandbox**.

## Prerequisites and usage

The host needs `devcontainer`, Podman with an active rootless Unix socket, Bash,
and ordinary Linux utilities. Verification also needs jq, OpenSSL and curl; the
focused environment bootstrap uses host ShellCheck. The canonical development lab owns
Go, Feature packaging/publication and the remaining check tooling. Host Go and
OpenCode are not required. Configure the user socket outside this repository if needed;
see [Podman's service guide][service]. No helper installs packages, starts host
services, or changes permissions.

From the checkout on the host:

```bash
cd "$(pwd -P)"
source .devcontainer/host/setup.sh
devcontainer up --workspace-folder "$PWD" --docker-path podman --docker-compose-path /usr/bin/false
devcontainer exec --workspace-folder "$PWD" --docker-path podman --docker-compose-path /usr/bin/false bash
```

The host-only setup helper exports the caller's UID/GID and socket selection and
checks the rootless connection. To select a different **local, user-owned** Unix
socket, export `DEV_PODMAN_SOCKET` before sourcing it. Save the `containerId` from
`up` for shutdown. Rebuild/recreate after changing host identity.

The root `Containerfile` owns the shared `build-base` and tool-equipped
`development` stages; `.devcontainer/devcontainer.json` selects the latter. Image
and tool pins live in that source, not in this guide. RPM repositories are rolling,
so rebuilds are not promised bit-identical. The root `.containerignore` allows
only the build definition, installed probes and application source/module inputs;
tests, examples, output, Git state and credentials are not image inputs. The separate
`build` and `runtime` targets are described in [application architecture](architecture.md).
Keep secrets outside the build context.

## Socket and workspace constraints

Only the checkout and user socket are mounted. The checkout must use the **same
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

## Verification and troubleshooting

For repeatable interactive local-profile targets, use the
[two-command manual profile trial](profile-trials.md). It builds the current native
binary in this lab and owns target identity, recovery and scoped shutdown.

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
