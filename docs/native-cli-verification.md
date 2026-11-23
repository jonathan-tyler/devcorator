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

### Focused native option and child boundaries

For parser/extraction work, `tests/native-cli/options.sh` runs independently of the
registry campaign. Bootstrap the canonical development lab using the
[development environment](development-environment.md), retain its exact ID, and
hold the existing host coordination file read-only while entering it and running
this check. Inside that nonroot lab, from the repository root:

```bash
run=$(mktemp -d "$PWD/tests/output/devcorator-native-options-XXXXXX")
FEATURE_OUTPUT="$run" FEATURE_OWNER="$(basename "$run")" \
  bash tests/native-cli/options.sh
```

The check compares direct installed-native and public-wrapper processes, after
verifying the installed version against the executable's admission pin. A small
external launcher records NUL-delimited native argv and then executes the unchanged
installed CLI; it neither imports the bundle nor replaces its parser. Cases cover
native booleans, aliases, explicit false, scalar and nargs consumption, invalid
inputs, separators, selector-looking values, genuine wrapper selection and opaque
exec tails. Successful configuration/build/packaging and child execution are distinct
from parser rejection. Only native log timestamp prefixes and the generated build
directory's timestamp suffix are normalized; stdout, diagnostics, argv and statuses
otherwise compare exactly. Build comparisons use an image-only definition without
customization metadata to avoid customization-dependent layers and cache progress.

The check builds the existing small runtime fixture and uses one uniquely labelled
disposable target, without publishing or installing Features. Cleanup removes that
target by observed ID and untags the owned fixture alias, retaining reusable image
and build caches. The host must separately stop and inspect the owned development
lab by exact ID. Output includes per-process vectors, streams, timing, comparison
results, source hashes and target identity. Ordinary Go tests skip this live proof;
controlled command tests still cover settings, admission, offline help and wrapper
composition more exhaustively. This focused comparison is not an upstream grammar
certification or a replacement for broader Feature/runtime interoperability checks.

### Full interoperability campaign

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
