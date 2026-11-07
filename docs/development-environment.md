# Go development environment

This is a trusted development environment for **local Linux/WSL, linux/amd64,
rootless Podman over a Unix socket**. It is not an agent sandbox. Docker, remote
hosts, other platforms, Compose, and product CLI behavior are not supported here.

## Prerequisites and launch

The host needs Podman with an already-active rootless user socket, the Dev
Container CLI (`devcontainer`), Bash, and ordinary Linux utilities. Smoke checks
also need `jq` and ShellCheck. No helper installs host packages, starts services,
changes security policy, or prunes storage. The host CLI orchestrates the outer
environment; the separately pinned CLI **inside** it drives the sibling proof.

From this checkout on the host:

```bash
export DEV_PODMAN_SOCKET="${XDG_RUNTIME_DIR:-/run/user/$(id -u)}/podman/podman.sock"
podman --remote --url "unix://$DEV_PODMAN_SOCKET" info
development/devcontainer.sh up
development/devcontainer.sh exec bash
```

If the socket is absent, configure/start your rootless user socket service
outside these helpers; see the [Podman service documentation][service]. Set
`DEV_PODMAN_SOCKET` to an alternative local rootless Unix socket if necessary.
Do not select `/run/podman/podman.sock` on the host (the usual rootful service),
open a TCP listener, or change socket permissions to make a check pass.

The host helper resolves this checkout's physical path, exports `DEV_UID` and
`DEV_GID` from the caller, and supplies them as image build arguments. Always
launch through it, or explicitly supply those variables and the socket path
when invoking the CLI yourself. It passes Podman through `--docker-path` and
sets `CONTAINER_HOST` to select remote mode. Compose is explicitly unavailable.

The image's `nonroot` user has the host UID/GID, `HOME=/home/nonroot`, a writable
home, and `GOPATH=/home/nonroot/go`. `--userns=keep-id` preserves the caller's
identity through the rootless namespace so the mounted socket is usable by that
user. Automatic CLI UID rewriting is disabled because the build already aligns
both IDs. Rebuild/recreate the container after changing host identity; never
reuse another user's container or broaden the socket mode. `postStartCommand`
checks the user/home and that the service actually reports rootless.

The workspace is bind-mounted at **the same canonical absolute path** inside
the outer container, rather than a `/workspaces` alias. Only this checkout is
mounted, not its parent or the host home. This is necessary because sibling bind
sources are resolved by the host Podman service, not by the CLI's filesystem.
Do not move the checkout while containers are running. No path translation or
remote-host filesystem synchronization is provided.

## Image and dependency provenance

`.devcontainer/Containerfile` selects the `development` target from Hummingbird
`go`, stream `1.27`, variant `builder`, canonical tag `1.27.3-builder`. Its
digest-only `FROM` pins the independently resolved **linux/amd64 child
manifest**, not the multi-platform index. The smoke sibling uses that same base
directly, avoiding inherited outer-container lifecycle/socket metadata.

Sources and refresh procedure:

- [Live Go catalog][catalog] and [tags][tags]: select a non-superseded builder.
- Resolve the selected tag using `skopeo inspect --raw docker://<pull-url>`;
  select the descriptor whose platform is exactly Linux/amd64. Independently
  inspect that digest's architecture/config before replacing either `FROM`.
- Required RPMs come only from Hummingbird's signed default repository, including
  versioned Node.js/npm packages and the remote-only Podman client. No Fedora
  fallback or third-party RPM repository is needed.
- The CLI version is pinned in the npm install command; `gopls` is pinned in
  `go install`. npm verifies registry integrity, and Go uses its normal module
  checksum verification. Review upstream releases when refreshing those pins.

Dependencies install at **image build time**, not startup. The build context is
only `.devcontainer/`, with an allow-list `.containerignore` for the two installed
helpers and Containerfile. Source, generated output, Git metadata, and credentials
are not image inputs. Keep personal credentials and secrets outside that context.

The base and two tool pins are immutable; RPM repositories remain rolling.
Rebuilding is a repeatable recipe, not a promise of bit-identical packages or
outputs. Keep the smoke's generated version log when diagnosing a rebuild, and
rerun it after dependency changes. Images/caches remain on the host for reuse.

## Verification and resource budget

Run on the **host**:

```bash
bash tests/check.sh
```

This fail-fast entry point checks shell syntax/ShellCheck and JSON, then runs
`tests/smoke.sh`. Before an outer build the host helper requires at least 10 GiB
free in the Podman graph store and 6 GiB available RAM. Builds run serially with
one build job and a 4 GiB memory limit; Go defaults to two compiler jobs and two
logical processors. Outer sessions have 2 CPUs, 4 GiB, and 512 PIDs. The sibling
has 1 CPU, 512 MiB, and 128 PIDs. Run only one smoke at a time on a constrained
host; these limits do not reserve capacity against unrelated host workloads.

The smoke builds the outer image without layer-cache reuse, starts a uniquely
labelled outer container, and checks effective UID/GID, writable HOME, every tool
version, and a compiled/executed temporary Go fixture. **Inside** that environment,
the installed CLI invokes `--docker-path dev-podman` to build, start, and execute
in a uniquely named sibling through the host socket. A fresh workspace marker,
build-time marker, expected command output, exact host container ID, and host
mount inspection prove the integrated path. Version output alone is not proof.

Missing-socket and wrong-user/inaccessible-socket checks must fail with actionable
diagnostics while the real socket's mode/ownership stays unchanged. Fixture
cleanup removes only the owned sibling and its labelled final image, without
pruning parent images/caches. A separately labelled sentinel must still exist;
the test harness removes that sentinel only after the preservation assertion.
The outer test subject is stopped and retained for inspection, including on
catchable failures. No shared resources are pruned.

Logs, temporary workspaces, and compiled fixtures remain under ignored
`tests/output/smoke.*`. The smoke prints their location and the retained outer
container ID. On failure, inspect `outer-up.log`, `sibling/up.log`, and socket
diagnostics there. Container-scoped `.devcontainer/*.sh` helpers must not run on
the host; use CLI `exec` or Podman `exec` to enter the intended container.

## Security and cleanup

The socket is mounted read-only at `/run/podman/podman.sock`; this **does not make
API access read-only**. Socket access grants host-user-equivalent Podman authority,
including arbitrary host bind mounts and code execution as that user. Run only
trusted repositories, CLI inputs, and extensions. Nonroot execution and
`no-new-privileges` do not turn that API connection into a sandbox.

The socket-consuming outer container uses `--security-opt=label=disable`, the
bounded per-container exception documented by Podman for socket access. This
does not disable host SELinux or relabel the socket. There is no privileged
container, nested engine, rootful service, or world-writable-socket workaround.

For an ordinary development session, save the exact `containerId` returned by
`up`, then stop that ID from the host when finished:

```bash
podman --remote --url "unix://$DEV_PODMAN_SOCKET" stop <container-id>
podman --remote --url "unix://$DEV_PODMAN_SOCKET" inspect <container-id>
```

Inspect exact retained smoke IDs before optionally removing their stopped
containers with `podman rm <container-id>`. Inspect their output directories before
removing specific generated fixtures/logs you no longer need. Keep reusable base
and development images. Never use global `system prune`, `image prune`, cache
deletion, or broad name-based container removal as this environment's cleanup.

[service]: https://docs.podman.io/en/latest/markdown/podman-system-service.1.html
[catalog]: https://api-hummingbird.hummingbird-project.io/v1/images/go
[tags]: https://api-hummingbird.hummingbird-project.io/v1/images/go/tags
