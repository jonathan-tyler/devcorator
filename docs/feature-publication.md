# Local Feature publication

`tests/publication/` owns disposable registry and Feature-authoring checks, not a
product publisher or registry component. Publication is an explicit installed
Dev Container CLI operation; application startup never publishes anything.

## Run the real OCI check

On the supported [rootless Podman host](development-environment.md), run:

```bash
bash tests/publication/verify.sh
```

The host also needs OpenSSL, curl, tar, jq and ShellCheck. Serialize engine-backed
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

Publishing and image-building resolution run in the host CLI. An exclusively
owned outer environment also resolves both manifests using its installed CLI.
The host endpoint is a random port bound only to `127.0.0.1`; the outer uses the
registry's unique DNS name and port 5000 on an isolated bridge. Outer loopback is
not host loopback. A generated override adds that bridge at outer startup,
without changing the normal Dev Container configuration, socket mount or
canonical workspace path.

## Reuse the registry fixture

`with-registry.sh command [args...]` owns startup, HTTPS readiness and cleanup.
It exports `FEATURE_REGISTRY` (host authority), `FEATURE_OUTER_REGISTRY` (bridge
authority), `FEATURE_NETWORK`, `FEATURE_CA`, `FEATURE_OWNER` and `FEATURE_OUTPUT`
to its child. It provides process-scoped `NODE_EXTRA_CA_CERTS` and an empty
`DOCKER_CONFIG`; curl consumers must pass `--cacert "$FEATURE_CA"`. It never
changes host trust, services or credential files. Use trusted synthetic payloads
only; the registry deliberately has no authentication.

For explicit native publication without the complete check:

```bash
bash tests/publication/with-registry.sh bash -c \
  'devcontainer features publish tests/publication/feature \
    --registry "$FEATURE_REGISTRY" --namespace synthetic'
```

The resulting native reference has the form
`<authority>/synthetic/greeting:1`, or an immutable `@sha256:...` reference. Use
it directly as a key in a JSONC profile's `features` object, with `{}` as its
options. References are observations, not a new pipeline schema. They are
consumable only while the fixture runs and only from a client that can reach the
authority and trusts the fixture CA. The child owns stopping and detaching any
development subjects it creates before returning.

## Ownership, cleanup and provenance

Unique output directories under ignored `tests/output/publication.*` contain
logs, profiles, lockfiles and immutable observations. The fixture removes its
registry container, data volume, network and generated CA/server material on
normal exit or catchable interruption. The full check separately stops and
retains its exact owned outer ID, removes disposable payload containers and
image tags, and verifies source hashes plus sentinel/shared-image preservation.
Reusable development images and build caches remain; there is no global prune.
An uncatchable interruption requires reconciling the printed exact identities
before cleanup. Do not operate on another run's resources.

The registry image pin and platform provenance are colocated in
`tests/publication/with-registry.sh`. The Feature and scripts are original MIT
project work, implementing the [native Feature distribution contract][distribution];
no upstream sample source is copied. This local HTTPS fixture does not establish
real private-registry security, authentication, cache reuse or public-release
readiness.

[distribution]: https://containers.dev/implementors/features-distribution/
