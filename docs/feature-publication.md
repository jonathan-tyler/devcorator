# Local Feature publication

`tests/publication/` owns disposable registry and Feature-authoring checks, not a
product publisher or registry component. Publication is an explicit installed
Dev Container CLI operation; application startup never publishes anything.

## Run the real OCI check

On the supported [rootless Podman host](development-environment.md), run:

```bash
bash tests/publication/host/with-registry.sh bash tests/publication/exercise.sh
```

The physical host also needs OpenSSL, curl and jq. The development lab supplies Go, ShellCheck,
tar and the publication CLI. Serialize engine-backed
checks with other work on a shared host using the host's scheduling mechanism.
The runner records capacity before building and preserves the development
environment's resource limits. Feature builds are serial and bounded separately.

The check publishes the original synthetic greeting at two native semantic
versions. It compares registry manifest/blob hashes, actual CLI canonical
identities, lockfile integrity and installed payload bytes. The same major
reference must advance while the old version stays unchanged. JSONC profiles
use only the native `features` field; the second profile omits the optional
`name`. Missing CA trust must reject both resolution and publication, leave the
major unchanged and leave the rejected version absent.

`exercise.sh` compiles and launches `TestPublicationAndTrust` in `exercise_test.go`.
Go owns packaging, publication, independent manifest/archive checks, consumer builds,
runtime assertions and consumer cleanup. To run only this coherent scenario group,
pass `-test.run=^TestPublicationAndTrust$` to the entry script. Its versioned phases
share a disposable registry channel and should run together, not as isolated subtests.
Ordinary `go test ./...` runs engine-independent checks and skips live groups;
the maintained entry scripts explicitly enable them.

Explicit packaging, publishing and image-building resolution run in the canonical
development container using its installed CLI; payload assertions run in target siblings.
The physical-host endpoint is a random port bound only to `127.0.0.1`; the lab uses the
registry's unique DNS name and port 5000 on an isolated bridge. Lab loopback is
not physical-host loopback. A generated override adds that bridge at lab startup,
without changing the normal Dev Container configuration, socket mount or
canonical workspace path.

## Reuse the registry fixture

`host/with-registry.sh command [args...]` owns registry/development-lab startup, HTTPS readiness,
exact-ID lab shutdown and cleanup. It uses `devcontainer exec` with that lab's configuration
and exact container ID to run readiness and its child command,
with `FEATURE_REGISTRY` set to the bridge authority and `FEATURE_CA`, `FEATURE_OWNER`
and `FEATURE_OUTPUT` identifying disposable resources. It provides process-scoped
`NODE_EXTRA_CA_CERTS` and an empty
`DOCKER_CONFIG`; curl consumers must pass `--cacert "$FEATURE_CA"`. It never
changes host trust, services or credential files. Use trusted synthetic payloads
only; the registry deliberately has no authentication.

For the complete component, native-process, local/OCI profile, lifecycle, auth and
published update/cache checks, select `bash tests/lab-checks.sh` as the child command.
For a focused batch, append group names, e.g.,
`bash tests/lab-checks.sh publication overlay-profile-runtime assembled-agent`.
The runner always includes the engine-independent checks and builds the native
executable once; each selected engine-backed group acquires its own scheduling slot.
When sharing an engine, set `DEV_COORDINATION_FILE` to the existing scheduling file
described in [development environment coordination](development-environment.md#sharing-one-existing-coordination-file).
The fixture adds only that read-only file binding, locks registry/lab setup and
cleanup, and releases the slot before child entry. The lab check runner acquires
the same object separately for each engine-backed check. Acquisition waits at most
60 seconds; exit 73 means defer rather than bypass another participant's lock.
If cleanup cannot reacquire the slot, it still stops/removes only this invocation's
owned resources and returns 73. This shutdown-only fallback never starts new work,
rebuilds, or removes shared images/cache; it avoids abandoning a running lab or registry.

Direct Podman calls manage and inspect registry/network/volume resources, correlate
exact subject IDs, and stop the lab. Child runners also use the engine directly for
target-sibling assertions and deliberate engine-specific negatives, not ordinary
development-container command entry. All siblings use the same physical-host engine
through the lab's mounted socket; there is no engine nested inside the lab.

For explicit native publication without the complete check:

```bash
bash tests/publication/host/with-registry.sh bash -c \
  'devcontainer features publish tests/publication/feature \
    --registry "$FEATURE_REGISTRY" --namespace synthetic'
```

The resulting native reference has the form
`<authority>/synthetic/greeting:1`, or an immutable `@sha256:...` reference. Use
it directly as a key in a JSONC profile's `features` object, with `{}` as its
options. References are observations, not a new pipeline schema. They are
consumable only while the fixture runs and only from a client that can reach the
authority and trusts the fixture CA. Child runners own disposable consumers;
the host wrapper owns its development subject and the registry.

## Ownership, cleanup and provenance

Unique output directories under ignored `tests/output/publication.*` contain
logs, profiles, lockfiles and immutable observations. The fixture removes its
registry container, data volume, network and generated CA/server material on
normal exit or catchable interruption. The full check separately stops and
retains its exact owned development-lab ID, removes disposable payload containers and
image tags, and verifies source hashes plus sentinel/shared-image preservation.
Reusable development images and build caches remain; there is no global prune.
An uncatchable interruption requires reconciling the printed exact identities
before cleanup. Do not operate on another run's resources.

The registry image pin and platform provenance are colocated in
`tests/publication/host/with-registry.sh`. The Feature implements the
[native Feature distribution contract][distribution]. This local HTTPS fixture does not establish
real private-registry security, authentication, cache reuse or public-release
readiness.

[distribution]: https://containers.dev/implementors/features-distribution/
