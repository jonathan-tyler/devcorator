# Native CLI interoperability verification

Use this focused campaign to compare the built native executable with the admitted
Dev Container CLI against rootless Podman. It uses small synthetic Features, not an
agent installation or private profile. Ordinary `go test ./...` skips the live test.

## Run the campaign

Use a clean committed checkout, the host prerequisites in
[development environment](development-environment.md), and an existing coordination
file shared by other engine-heavy work. From the physical host, run in Bash:

```bash
(
  set -euo pipefail
  : "${DEV_COORDINATION_FILE:?Select the existing shared coordination file}"
  test -f "$DEV_COORDINATION_FILE"
  test ! -L "$DEV_COORDINATION_FILE"
  exec 9< "$DEV_COORDINATION_FILE"
  flock -w 60 -E 73 9
  env -u DEV_COORDINATION_FILE FEATURE_TEST_PREFIX=devcorator-native-cli- \
    bash tests/publication/host/with-registry.sh \
    bash tests/native-cli/exercise.sh 9<&-
)
```

The outer descriptor holds the scheduling slot throughout startup, all tests and
development-subject shutdown. The registry fixture must not acquire the same slot
again; that is why its coordination variable is unset. Allow up to 45 minutes for
the test driver, plus the bounded host launch and cleanup. Run engine-heavy
campaigns serially. A failed or timed-out run is not successful verification.

The existing host fixture launches a unique canonical development subject and an
owned, disposable HTTPS registry on a dynamically allocated loopback port. It
generates synthetic TLS trust, isolates registry configuration and runs packaging
and publication inside the development subject. No operational registry, real
credentials, shared mutable volume or fixed published port is needed.

## Oracles and retained output

Ignored `tests/output/` contains the effective lab configuration, exact subject ID,
tool identities and per-command arguments, timing, streams and outcomes. The
`native-cli/` child contains the built executable's revision/digest, Feature
manifests, before/after source hashes and exact-ID target inspections.

The campaign checks:

- Native and wrapped Feature packaging and Template publish/apply effects, manifest inspection,
  configuration JSON, caller-relative paths, child cwd, argv boundaries, opaque
  wrapper-looking child arguments, stderr and a delegated failure status.
- Default, settings-relative and explicit caller-relative engine paths, including
  spaces, home fallback and an unavailable but irrelevant Compose provider.
- Explicit profiles and repeated additional Features on `up`, `build` and
  `read-configuration`, project option precedence, conflict rejection, plain
  redirected warnings and a real stderr-only Linux PTY with separate JSON stdout.
- Direct-native configuration, profile and repeated-additional value comparisons using a local
  synthetic Feature. Default and explicit string/boolean options have independent
  installed-byte assertions. Scalar, null, array, nested and large numeric values
  record native acceptance or rejection and require wrapper parity, not universal
  native support. Rejected cases must leave no target and preserve source,
  settings and lockfile bytes just like positive cases.
- Native dependency deduplication, different option/version installations,
  hard/soft ordering and cycle outcomes, compared with independently read installed
  marker lines. Restart reuse preserves the exact target and installed markers.
- Unchanged project/profile/settings/lockfile hashes, a running unrelated-subject
  data sentinel, exact target IDs/states and preservation of pre-existing images.
- Native-created and wrapped-created subjects, running/stopped reuse with same and
  different selected profiles, retained installed bytes and stderr-only correlated
  reuse warnings. Default, explicit replacement-label and legacy lookup, distinct
  workspace/config associations, override-only source roots and duplicate native
  selection have independent label/ID observations. Unique-match explicit recreation
  installs the new marker while preserving same-workspace/different-config subjects.
- Build/config input versus existing instance image/installed bytes, direct and
  wrapped exec argument/stream/status/TTY behavior, and harmless setup/lifecycle
  writes on separate owned subjects. These operations are not all read-only.
- Root, conventional and named project definitions, including a nested project
  whose build reads parent-relative input bytes. Native and wrapped inspection,
  build and startup use explicit synthetic marker selections. Independent reads
  establish installed payload/marker bytes, project user, initialization cwd,
  container hook cwd and workspace substitutions across paths containing spaces.
- Recursive discovery through hidden/ignored directories without following Git
  metadata or directory symlinks; malformed-candidate isolation, zero/multiple
  noninteractive rejection, explicit config/workspace overrides, and real terminal
  selection/cancellation with separate JSON stdout. Engine events and unchanged
  container/image/settings state bound the discovery and cancellation no-effect check.

For just the project configuration/path slice, append
`-test.run '^TestNativeCLI/Project'` to the `exercise.sh` command above. The shared
setup still builds the executable, publishes harmless synthetic markers and owns
the preservation sentinel. `ProjectConfigurations` compares native and wrapped
image/build operations; `ProjectDiscovery` observes filesystem and terminal
selection without building or starting a project. Keep the full campaign when
changing forwarding, settings or additional-Feature composition as well.

For the independently selectable value slice, append
`-test.run '^TestNativeCLI/FeatureValues$'`. It uses local Feature source copies
without publishing markers or requiring a registry, while retaining the canonical lab, tool identity,
preservation sentinel and exact-ID cleanup. Each `value-*-observation.json` records
the literal input, native status/outcome and independently read installed bytes;
per-command streams retain the native rejection details. These observations do not
replace controlled process tests for lossless raw forwarding before native parsing.
The configuration comparator matches wrapped `up`'s native configuration entry.
A separate `native-additional` observation exercises the native JSON flag parser;
its handling of nested objects can differ from the native configuration parser.
Do not coerce values or require those distinct native entry paths to agree.
The value probes also compare a profile-provided read-only runtime binding with
the equivalent project binding on the native and additional-input routes. Exact
mount inspection and independent payload reads establish runtime availability
without including that payload in the installed Feature values.

For the reuse and command-effect slice, append
`-test.run '^TestNativeCLI/(Reuse|CommandEffects)$'`. The shared setup and sentinel
still run. Individual coherent subgroups can be selected with Go's slash-separated
test filters; each establishes its own subjects rather than borrowing another test's.

For the independently runnable monorepo parent-build slice, append
`-test.run '^TestNativeCLI/MonorepoParentBuilds$'` instead. Add `/flat$` or
`/directory$` to select one original config location. Both layouts keep the
Containerfile in the child and COPY inputs inside the parent context. Caller,
parent, child and config-directory decoys distinguish path-base errors. Each
layout creates separate fresh native and wrapped targets with explicit config
and workspace paths; only the wrapped target receives the explicit immutable
synthetic marker profile. Native authoring uses `--no-lockfile`.

Independent engine inspection and target reads check parent bytes, child build
content, the final child stage, original project mount, nonroot user, declared cwd,
initialization and container-hook resource identity, profile marker and absence
of a runtime socket. Per-participant `monorepo-*-paths.json`, `*-observed.json`,
image/target inspections and source comparisons retain the identities and distinct
assertion results. The shared setup still owns fixture publication and the
preservation sentinel; target removal and host-recorded development shutdown stay
separate. This is synthetic build/path proof, not an agent-profile installation
or a broader platform/lifecycle matrix.

Controlled executable tests remain responsible for exhaustive command inventory,
signal propagation, malformed/missing/mismatched CLI admission, invalid settings
and synthetic auth error paths. The live campaign is representative interoperability
proof, not every upstream flag, Docker/Compose support, private authentication or
agent usefulness. Source-only tests cannot replace it.

The direct native `up` baseline uses `--no-lockfile` to avoid an intentional
authoring write. Wrapped automatic overlays run without that opt-out and must
preserve the source lockfile. Both retain the same native Feature graph semantics.

## Lifecycle disposition

Go cleanup removes only targets selected by this invocation's unique owner label
and verifies their disappearance by exact ID. The host fixture stops and retains
its development subject, independently records its final exact-ID state, and
removes only its disposable registry, data volume and network. Reusable images and
shared caches remain. Retain the reported IDs and output when investigating a
failure; reconcile ownership and current state before resuming after an uncatchable
interruption. Never prune the engine or stop an unrelated development subject.
