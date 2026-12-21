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
verifying the installed version against the independently selected test version. A small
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

### Focused build-input boundaries

Use the same prepared development lab and host-held coordination lock as above.
The focused run requires the pinned Hummingbird `core-runtime` fixture base
already present in the local Podman image store. It does not publish Features or
pull a replacement base. Inside the lab, from the repository root:

```bash
run=$(mktemp -d "$PWD/tests/output/build-inputs.XXXXXX")
FEATURE_OUTPUT="$run" FEATURE_OWNER="$(basename "$run")" \
  bash tests/native-cli/build-inputs.sh
```

The check compares direct native and wrapped `up` for conflicting ignore files,
`.dockerignore` alone, and a child context that cannot copy a parent-only file.
The native CLI and Podman providers execute normally after recording the original
project build context and the CLI-selected named Feature context, and inspecting
wrapper staging for synthetic marker bytes. The default mapped route must not
build a separate Feature-content image.

The explicit legacy build case installs the same synthetic overlay, checks that
Podman receives the scoped scratch image and that the final build uses that image,
and refuses any attempt to write the native fixed tag. Both routes must receive
the installed wrapper's build caps independently of project options.

The driver probes input write access as the lab user and the actual read-only
target workspace mount. It compares pre- and post-run source snapshots,
including lockfiles and Git state.

Output under `tests/output/` retains the commands, outcomes, source snapshots,
staging inventories and exact engine cleanup records. Only owned target
containers and tags are removed; the lab must be stopped separately by exact ID.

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
- HTTPS tarball installation through project, profile and additional selections,
  compared with direct-native installed marker and resource bytes. Relative-local
  project/profile/additional resources retain their original roots, including
  colliding local reference text and profile-local ordering. Native-invalid and
  missing tarball references remain errors; conflicting additional options do not
  contact the fixture or create subjects/images.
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

For the HTTPS and local-origin slice, append
`-test.run '^TestNativeCLI/NativeReferences$'`. Its HTTPS server runs only inside
the test process in the development lab, binds an available loopback port, and
serves a generated harmless Feature archive. Only test child processes receive
its certificate through `NODE_EXTRA_CA_CERTS`; no host or system trust store is
changed. The server is closed during test cleanup. Endpoint identity, archive
digest, request paths, separate native/wrapped streams/status and installed
resource reads remain in the campaign output. Recognizing HTTPS syntax does not
promise that arbitrary URLs are valid Features or reachable.

The same HTTPS/local-origin checks can run independently inside an already bootstrapped
canonical development lab, without starting a registry or publishing OCI fixtures.
Hold the engine scheduling slot through the checks and owned development shutdown.
Select a fresh output directory beneath ignored `tests/output/` and a unique owner:

```sh
DEVCORATOR_LIVE=1 FEATURE_OUTPUT=/absolute/owned/output FEATURE_OWNER=devcorator-reference-proof \
  go test -count=1 -v -timeout=20m ./tests/native-cli -run '^TestNativeReferences$'
```

The output parent must exist; the test refuses an existing `native-references` child.
Both entry points also compare a profile read-only runtime binding with its native
equivalent alongside HTTPS and local Feature installation. Exact-ID inspection and
target reads establish the source, destination, access mode and mounted bytes.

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
signal propagation, unusable CLI rejection, untested CLI warning and wait, invalid settings
and synthetic auth error paths. The live campaign is representative interoperability
proof, not every upstream flag, Docker/Compose support, private authentication or
agent usefulness. Source-only tests cannot replace it.

## Project-name processing without installation

For optional project-name validity, run the independent process comparison inside
the canonical development environment. It does not need a registry, installed
Feature, built project image, or target container. Hold the existing shared
coordination slot on the host around entry and execution, as for the campaign
above, and stop the owned development subject from the host afterward.

From the repository root inside the development environment:

```bash
set -euo pipefail
export FEATURE_OUTPUT
FEATURE_OUTPUT=$(mktemp -d "$PWD/tests/output/project-names.XXXXXX")
export FEATURE_OWNER
FEATURE_OWNER=$(basename "$FEATURE_OUTPUT")
DEVCORATOR_LIVE=1 go test -count=1 -v -timeout=10m ./tests/native-cli \
  -run '^TestProjectNameProcessing$'
```

This compares direct admitted CLI and explicit-profile wrapper inspection for
omitted, string, null, numeric, boolean, object, array, empty and blank project
names. Config-only, override-only and combined selections use JSONC source and
explicit workspace paths; the combined case distinguishes config identity from
effective override content. Native failure is an observed outcome, not a test
assumption that every name is valid. Status and native error diagnostics, or the
successful name, image and workspace substitution, must agree.

The same check uses real PTYs to select duplicate usable labels and fallback
workspace labels, then cancels startup before delegation. It retains separate
stdout, terminal transcripts, source/settings/staging snapshots and engine-event
observations under its output directory. Presentation is not a runtime identity.

The direct native `up` baseline uses `--no-lockfile` to avoid an intentional
authoring write. Wrapped automatic overlays run without that opt-out and must
preserve the source lockfile. Both retain the same native Feature graph semantics.

## Local Feature metadata without publication

For local metadata delegation and installed-order checks without a Feature registry,
run the independent host entrypoint from a clean committed checkout:

```bash
DEV_COORDINATION_FILE=/absolute/path/to/existing-file \
  bash tests/native-cli/host/verify-metadata.sh
```

This bootstraps the canonical development configuration with only a unique subject
name, retains its existing same-path workspace and read-only socket mounts, and
holds the existing scheduling file open read-only through checks and shutdown.
Contention returns 73 after 60 seconds; set `DEV_COORDINATION_WAIT` to another
bounded wait in seconds when coordinating longer campaigns.
Go formatting, vet, component/process/architecture tests and the live
`TestNativeMetadata` run inside that tooling environment. The targets have no
socket access and use synthetic local Features; no publication or operational
Feature registry is involved.

The untouched-metadata matrix compares direct and wrapped `up` for absent, valid,
null and scalar-malformed `installsAfter` at both project and profile resource
roots. The direct profile comparator selects the same profile-owned tree beneath
the project's `.devcontainer/`, as required for native local Features; the wrapper
selects its Features-only profile fragment without changing its outer shape.
Native outcomes, including failure, are the comparator rather than an
independent metadata schema. Public preparation checks retain exact metadata
bytes and unknown fields. The installed-order case selects identically named
local Features from both roots, reads independent resource markers inside the
target, checks each support-before-ordered edge, and verifies that staging changed
only the selected ordering-reference token. Unselected local ordering entries and
unrelated metadata remain unchanged. The component/process tests separately check
preservation of unselected OCI entries without native resolution; the admitted CLI
may contact their registries even for soft ordering, so the registry-free live
case does not use them.

Ignored output contains separate argv, streams, status/timing records, comparison
JSON, staged bytes, source/settings/lockfile hashes, target inspections and the
host's exact-ID development shutdown observation. The subject is stopped and
retained; reusable images and caches are not pruned. This focused check does not
replace the published native dependency-graph campaign above.

## Lifecycle disposition

Go cleanup removes only targets selected by this invocation's unique owner label
and verifies their disappearance by exact ID. The host fixture stops and retains
its development subject, independently records its final exact-ID state, and
removes only its disposable registry, data volume and network. Reusable images and
shared caches remain. Retain the reported IDs and output when investigating a
failure; reconcile ownership and current state before resuming after an uncatchable
interruption. Never prune the engine or stop an unrelated development subject.
