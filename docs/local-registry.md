# Local registry

Use the native executable on a Linux/amd64 host with rootless Podman to manage a
local, unauthenticated CNCF Distribution server. The server is a standalone
application; Devcorator supplies convenience lifecycle policy, not an OCI protocol
implementation or a publisher.

```sh
devcorator registry start
devcorator registry status
devcorator registry build
devcorator registry stop
```

Defaults are `http://localhost:5000`, container `devcorator-registry`, and named
volume `devcorator-registry-data`. Every operation accepts `--port`,
`--container-name`, and `--data-volume`; repeat the same selections on subsequent
operations. Output reports the resolved endpoint, container name/ID, image tag/ID,
managed image ID and volume. The image tag is local and selected by container name.

```sh
devcorator registry start --port 5100 --container-name local-features --data-volume local-features-data
devcorator registry stop --port 5100 --container-name local-features --data-volume local-features-data
```

The management commands require Podman in `PATH`, not the Dev Container CLI.
Help needs neither program. The distroless help runtime does not bundle Podman,
the Feature client, or an engine socket; use the native executable in the trusted
host environment instead of treating that image as a product orchestrator.

## Ownership and restart behavior

`start` builds from resources embedded in the executable only when its managed
image is absent, then waits up to 15 seconds for the Distribution API. Builds use
normal cache reuse and may need registry network access to obtain the pinned base.
The server runs as UID/GID 65532 with a read-only root filesystem and a writable
named data volume. Only IPv4 loopback is published; this is not a LAN service,
authentication boundary, permanent service installation or remote HTTPS setup.

A matching running instance is reused without restarting. Unowned images,
containers or volumes and changed container configuration are refused, never
taken over. Correct selections or resolve those resources explicitly outside
Devcorator; do not broaden socket permissions or switch to rootful/privileged use.
A port conflict is diagnosed without interrupting its existing listener.

`build` explicitly rebuilds the selected image but does not stop or restart its
container. If the image identity changes, `start` refuses a still-running older
image. Explicitly `stop`, then `start` to adopt the new image: only a stopped owned
container is recreated as necessary. The data volume is reused. `stop` never
deletes the container's published data or its volume.

`status` reports `absent`, `stopped`, `running-unready` or `ready`, including the
running container's image and the current managed image separately. Successful
status and management operations exit 0; running-unready or operational failures
exit 1; invalid command arguments exit 2. Readiness is a local Distribution API
probe, not a claim that any Feature was published or installed.

## Independent application and Feature client

Build the application directly, without Go or Devcorator:

```sh
podman build --tag localhost/local-distribution applications/registry
podman volume create local-distribution-data
podman run --name local-distribution --user=65532:65532 --read-only \
  --cap-drop=all --security-opt=no-new-privileges \
  --publish 127.0.0.1:5100:5000 \
  --mount type=volume,src=local-distribution-data,dst=/var/lib/registry \
  localhost/local-distribution
```

Keep the volume when stopping/recreating that server. The original Containerfile
and configuration are embedded unchanged in the native executable, allowing a
local build without the source checkout. The base image's upstream licenses and
notices still apply; see [third-party notices](../THIRD_PARTY_NOTICES.md).

Publication is an explicit external-client operation, e.g.,
`devcontainer features publish <feature-directory> --registry localhost:5100 --namespace synthetic`.
Management never publishes implicitly. Feature references are resolved by the
external Dev Container CLI, not by a Devcorator `publish` or `up` command.

The real-client check uses CLI 0.90.0: it selects plain HTTP for `localhost`, not
ordinary sibling DNS aliases. The check starts an independent sibling server
sharing the development lab's network namespace, listening explicitly on its
loopback with **no host port publication**. It publishes bundled synthetic
configuration, builds a consumer through an immutable Feature reference, compares
installed bytes/ownership, and repeats consumption after server recreation against
the same filesystem-backed volume without republishing. This topology is a test
fixture, not a new product networking promise.

## Verification

Run `bash tests/registry/verify.sh [all|native|client]` from the host, with the
configured lab prerequisites described in [development environment](development-environment.md).
The default is `all`. The native group tests source-free binary delivery using
Linux Landlock filesystem confinement in the existing lab (failing closed if
unavailable), without exposing its socket to another container. It tests automatic construction, matching
reuse, real readiness states, safe refusals, actual changed-image rebuild/adoption
and published-manifest retention. The independent client group tests direct
application construction and real Feature publication/installation/persistence.
Generated artifacts are under ignored `tests/output/`; development labs finish
stopped and retained, while disposable servers, volumes and test tags are removed.
Run the ordinary `bash tests/verify.sh` and environment checks separately.
