# Native profile application

Use the native executable on nonroot Linux/WSL amd64 with the installed Dev Container
CLI and rootless Podman:

```sh
devcorator up --workspace-folder /absolute/project --profile /absolute/profile
```

Every forwarded operation admits only the exact Dev Container CLI version embedded in
the executable from `components/profiles/internal/core/devcontainer-version.txt`.
Missing, unreadable, malformed and unequal installed versions fail before engine
work or effective-state creation. Diagnostics name the required and observed
versions and how to install/select the required executable on `PATH`. Help remains
facility-independent. [Registry management](local-registry.md) does not use CLI admission.
See [CLI candidate verification](cli-compatibility.md) before evaluating another version.

The profile directory contains one JSONC `devcontainer.json` with required native
`features` object, optional `name` and optional native `mounts`. Other top-level
properties are rejected.
Each Feature reference's JSON value is preserved for native processing; the wrapper
does not impose an inner-value type schema or coerce values. Wrapper preparation
of null, numbers or arrays does not establish that the installed CLI accepts them
or installs the intended options. Native validation and installation remain native
outcomes, not a consequence of successful composition. Local references start
with `./` or `../` and resolve from the profile directory; OCI references are
resolved by the Dev Container CLI. There is no profile lookup, combination,
publication, generic configuration merge, shell command or credential synchronization.

## Optional runtime mounts

A profile can add explicit runtime bindings without changing the source project's
definition or using Feature metadata for runtime data:

```jsonc
{
  "features": {},
  "mounts": [
    "type=bind,source=${localEnv:HOME}/shared-data,target=/shared-data,readonly",
    { "type": "volume", "source": "tool-cache", "target": "/tool-cache" }
  ]
}
```

Omitting `mounts` or using `[]` adds none. Entries are native Dev Container mount
strings or objects. Objects accept only `type` (`bind` or `volume`), optional
`source`, and required `target`; they have no `readonly` or `readOnly` field.
Use a native string with explicit `readonly` for a read-only binding. Omitting that
option requests the runtime's ordinary writable behavior; object form does not
imply read-only access. String options are forwarded intact, not converted to a
lossy object or silently discarded.

Profile validation checks the array and native object shape, not a second mount
grammar. Native string syntax, option validity, source existence/permissions and
runtime restrictions belong to the admitted CLI and engine. Destination inspection
exists only to assess safe composition and compare declarations conservatively;
an unassessable destination rejects rather than forwarding an unchecked overlay.
Unknown or repeated options with an assessable destination are forwarded intact,
so a successful `build` or configuration inspection need not imply a valid runtime
mount. Native runtime failure is returned without fallback or option removal.

Mounts behave as declarations in the selected ordinary definition. Absolute bind
sources remain absolute; literal relative sources are **not** rebased against the
profile, source config, selected workspace or disposable staging directory. The
native CLI is invoked from the original caller cwd, leaving relative-source
acceptance or failure to the native CLI/runtime. `${localWorkspaceFolder}` denotes
the selected original workspace, not staging; `${localEnv:NAME}` and its native
default syntax retain local-environment substitution. Volume names remain names.
No shell evaluation or alternative path/template language is applied.

Different declarations or access options for the same normalized destination
reject before native creation/start/replacement. Equivalent duplicates can coalesce
without weakening access. A profile mount cannot replace a declared project,
workspace or socket mount, or cover one from an ancestor destination. This also
protects mounts declared in native runtime arguments. Independent nested
destinations are retained: adding `/cache/nested` does not remove the project's
`/cache` mount. Targets must resolve to absolute container paths using native
environment/workspace variables so the application can check collisions without
exposing source values. Errors identify the declaration index, not mounted
contents or environment values.

Mounted source bytes are not read or copied into Feature payloads, build contexts
or images by profile application. `build` and `read-configuration` expose the
effective mount declarations but do not install runtime data or prove mounted
payload availability, permissions or readiness. Use synthetic data when separately
verifying read-only read/write denial or writable host updates.

## Commands and settings

The wrapper delegates the installed CLI's command surface, including Feature and
Template authoring, `build`, `exec`, `set-up`, `run-user-commands`, `outdated` and
`upgrade`. It does not maintain a command allowlist. Arguments retain their boundaries,
cwd, separators, native streams/JSON and exit/signal statuses; no shell is inserted.
Arguments after an `exec` child command are opaque to the wrapper. Top-level and
command help provide wrapper usage without reading settings or requiring tools;
use `devcontainer <command> --help` for detailed native options.

Explicit `--profile DIR` is translated only for `up`, `build` and
`read-configuration`. Those commands also combine repeated `--additional-features`
JSON objects with the profile into one upstream object. These inputs must be valid
JSON objects with nonempty reference keys, but their inner values follow the same
native-delegation rule as profile values. Equal duplicate options succeed;
conflicting additional options reject, without merging option objects. Numeric
comparison preserves exact decimal values, including within arrays and objects;
equivalent representations such as `42` and `42.0` compare equal without rewriting
the selected raw value. Repeating native flags directly does not establish the
same multi-input composition behavior.
When the project selects the same reference with different options, project options
win with a stderr-only warning (yellow on a color-capable terminal, plain with
`NO_COLOR`, a dumb terminal or redirected output). No option values are printed.
Native dependency identities, version distinctions and hard/soft ordering remain
the Dev Container CLI's responsibility; there is no custom solver or version winner.

The optional JSONC settings file at `$XDG_CONFIG_HOME/devcorator/config.jsonc`
(fallback `~/.config/devcorator/config.jsonc`) accepts:

```jsonc
{
  "dockerPath": "podman",
  "dockerComposePath": "podman-compose",
  "profilesDirectory": "profiles",
  // Optional existing secret name, for up only.
  "authSecret": "existing-podman-secret-name",
}
```

The first three defaults are shown above. `profilesDirectory` is validated and
stored as a collection path only: it does not enable discovery or selection.
Configured relative filesystem paths are relative to the settings directory;
executable basenames use `PATH`. Explicit native `--docker-path` and
`--docker-compose-path` override settings and remain caller-relative, including
paths with spaces. Paths are not shell-evaluated, installed or written back.
Explicit filesystem-relative provider paths are made absolute from the caller's
cwd before delegation, so native subprocess cwd changes do not reinterpret them.
Provider defaults are passed only to commands supporting those flags; `set-up`
receives only the engine path and `outdated` receives neither. There is no wrapper
Compose probe for image/build operations. Configurable paths do not establish a
tested Docker/Compose support matrix. Registry management remains independent.

## Source and environment identity

With an explicit profile, `up`, `build` and `read-configuration` discover project
definitions recursively beneath cwd or `--workspace-folder`. Supported layouts are
`<P>/.devcontainer.json`, `<P>/.devcontainer/devcontainer.json` and
`<P>/.devcontainer/<name>/devcontainer.json`, including nested projects. The project
workspace P is not the config directory, caller cwd or in-container `workspaceFolder`.
Hidden and Git-ignored directories are included; Git metadata and directory
symlinks are not followed. Invalid or non-single-container candidates are reported
on stderr without hiding eligible alternatives. Discovery does not run hooks,
launch containers, stage overlays or write settings.

Zero candidates fails; one selects without a terminal. Multiple candidates use the
built-in terminal picker on stdin/stderr, leaving stdout for native JSON. The picker
shows config and workspace paths as well as names, so duplicate names and spaces
do not lose identity. Ctrl-C or EOF cancels before launch and persists no last choice.
Without a terminal, disambiguate explicitly:

```sh
devcorator build --profile ./profile \
  --config './project/.devcontainer/named config/devcontainer.json'
```

Explicit `--config` (or native `--override-config`) bypasses discovery and the picker.
Its supported layout derives P; a nonstandard config requires `--workspace-folder`.
When both are supplied, `--config` determines source identity and project selection;
`--override-config` supplies the contents to stage, not a third identity axis.
Relative project Feature/build inputs and lockfiles remain rooted at the source
config, even when the override file is in another directory.
An explicit workspace, including the native positional build workspace, overrides
derived P. Relative inputs resolve from caller cwd, before staging. Selection is
reported with the config and workspace paths on stderr, never native JSON stdout.
Selection is limited to explicit-profile operations: unrelated forwarding, configuration-only
auth, exec, authoring, help and registry do not acquire profile/project pickers.
Profile collections and portable mode are not implemented.

Overlay operations preserve project definitions and lockfiles.
Build definitions retain their original Dockerfile/context paths; Compose files
retain their original paths. The focused native CLI campaign exercises image and
small single-container builds on rootless Podman on Linux/WSL amd64, including
parent-relative build inputs and separate host/container workspace paths. Compose
and a broader platform/engine matrix are not established by that campaign.

The CLI's local Feature containment rule requires a disposable effective workspace.
Only the selected local Feature trees and project lockfile are copied there. The
effective configuration retains the project's image, workspace mount, user, hooks
and workspace substitutions. Initialization commands retain their original
workspace cwd and string/argv/parallel-object semantics in the CLI invocation
context: the physical host when invoked there, or the development container when
invoked inside the lab. Other lifecycle commands
run natively in the project's container workspace. Parallel object entries have
no promised ordering relative to each other.

Local source trees must contain regular files and directories, not symlinks or
special files. Project options take precedence over additional selections. The
application does not merge profile names into the project's definition.
Native resolution writes only the disposable
lockfile, not the source lockfile. Image-based Feature builds use a component-local
Podman provider with a 512 MiB memory cap and one build job.

The native command's stdout bytes/JSON and delegated failure or signal status are
preserved; no wrapper `reused` field is added. The component's Go `Apply` API
separately returns container, effective-state and reuse identities.

For native `up`, default lookup uses the original host workspace and selected source
config path: `devcontainer.local_folder` and `devcontainer.config_file`. Workspace-only
legacy matching is retained. Explicit native `--id-label` values replace inferred
lookup labels; include every label needed for your intended identity. Profiles,
profile contents, temporary effective paths, image/display names, incidental mounts
and the in-container workspace path do not add lookup axes. A container made directly
by the native CLI does not need wrapper provenance or effective-state labels to match.
Contradictory known source identity or auth bindings are still rejected; missing
wrapper metadata alone is not a conflict. Explicit labels do not acquire an inferred
source-config constraint.

A stopped match starts; a running match is reused without automatically rebuilding
its image, installing the selected profile's Features anew or applying changed
runtime mounts. Changes at the same config/profile path are not an update operation.
On established reuse, stderr names
the actual returned container and warns that installed customization may differ,
without claiming its origin or profile equality. Fresh creation stages the selected
Features and runtime mount declarations and has no reuse warning; this alone does
not prove runtime permissions or readiness. Incomplete, drifting or uncorrelated engine
observations produce an uncertainty advisory instead of an installation claim.
Observations are not atomic against external engine changes.

Duplicate exact label sets keep native first-non-removing selection and status;
there is no `up` target picker, duplicate-match rejection or profile-mismatch gate.
Do not rely on a stable ordering among duplicates. Only explicitly requested native
`--remove-existing-container` replacement removes a match; a completed replacement
is not reuse of the removed ID. With duplicate matches, native lookup after creation
can return a surviving older match rather than the newly created instance. Correlate
the returned ID with an independent inspection; a successful command alone does not
establish which image or customization you are using. Keep effective state while a created container exists.
Failed creation/lifecycle retains effective state for diagnosis and does not report
a partially configured container as a customized success.

These identity rules follow the admitted CLI baseline's
[label lookup](https://github.com/devcontainers/cli/blob/v0.90.0/src/spec-node/utils.ts#L717-L760),
[container selection/start/create](https://github.com/devcontainers/cli/blob/v0.90.0/src/spec-node/singleContainer.ts)
and [command contracts](https://github.com/devcontainers/cli/blob/v0.90.0/src/spec-node/devContainersSpecCLI.ts).
See the [configuration reference](https://containers.dev/implementors/json_reference/)
for workspace, Feature and lifecycle properties. Recheck version-specific behavior
when changing the admitted version.

### Command effects and shared workspace safety

- `build` applies selected Features to image construction. Its intermediates are
  not the development container; it does not inspect or update one for an advisory.
- `read-configuration` resolves config/profile input and returns native structured
  output, not an attestation of installed Features. It creates no development instance.
- `exec` intentionally runs in an existing container, preserving child arguments,
  streams, status and terminal access. It has no profile prompt, installation or
  routine reuse warning.
- `set-up` and `run-user-commands` retain native setup/lifecycle mutation. They are
  not read-only inspection commands or a new Feature installation interface.
- Feature/Template tooling, help, version and registry operations retain their own
  effects without an unsolicited profile picker or reuse probe. Native authoring
  may deliberately modify its selected inputs; profile staging does not rewrite them.

The development container and sibling environments can share a writable checkout.
Lifecycle hooks, `exec` and native authoring may change that shared workspace; a
separate container is not a separate copy or a boundary for untrusted work. Preserve
uncommitted changes and coordinate concurrent writers before executing those operations.

To exercise an explicit attach lifecycle with the recorded CLI, use its
`run-user-commands` operation against the returned effective workspace/config and
container ID. `exec` does not itself establish an attach event.

## Runtime auth

The CLI reads optional JSONC at `$XDG_CONFIG_HOME/devcorator/config.jsonc`, falling
back to `~/.config/devcorator/config.jsonc` when XDG_CONFIG_HOME is unset or empty:

```jsonc
{
  // A secret name only, never credential bytes or an auth-file path.
  "authSecret": "existing-podman-secret-name",
}
```

The settings file is the only auth selection interface; `--auth-secret` is not
supported. A missing file or key means no injection. Malformed JSONC and invalid
supplied names fail before launch; only the selected secret's existence/access
is checked. Names use letters, digits,
underscore, dot or hyphen, beginning with a letter or digit. Help never reads
settings, and the CLI never writes them. Unknown keys are left available for future
extensions at this same path. Auth is never injected into build, authoring or unrelated
forwarded operations. See the runtime defaults above; profile discovery is not implemented.

The resolved name identifies an existing Podman secret; it never supplies credential
bytes or reads host auth. The supported account
must be declared, have consistent image/project `HOME`, and use
`updateRemoteUserUID: false`. The auth target is
`$XDG_DATA_HOME/opencode/auth.json`, falling back to
`$HOME/.local/share/opencode/auth.json`. A configured data directory must be a
concrete path beneath that user's home.

Podman mounts the secret with that account's UID/GID and mode `0400`. Runtime-only
preparation makes the data-directory ancestors beneath the home user-owned and
mode `0700`, before native lifecycle hooks run. No credential content is copied
into a Feature, build context or image. This is read-only application use, not a
refresh broker: an application write or refresh can fail and is not repaired by
host synchronization. Do not use the test suite with real credentials; it creates
and removes only its own generated dummy secret.

## Verification

### Monorepo build path checks

A child project can own its Containerfile while building from its parent directory.
Both build paths are relative to the **original config directory**, not the caller,
profile or disposable effective config directory:

- For `monorepo/child/.devcontainer.json`, use
  `"build": {"context": "..", "dockerfile": "Containerfile"}`.
- For `monorepo/child/.devcontainer/devcontainer.json`, use
  `"build": {"context": "../..", "dockerfile": "../Containerfile"}`.

Both select `monorepo` as context and `monorepo/child/Containerfile` as the build
definition. A `COPY shared/payload /payload` instruction in that file addresses
`monorepo/shared/payload`, not `monorepo/child/shared/payload`; keep COPY sources
inside the context. Select the child workspace, config and synthetic profile
explicitly when invoking the wrapper from another directory, e.g.:

```sh
devcorator build --workspace-folder ./monorepo/child \
  --config ./monorepo/child/.devcontainer.json --profile ./synthetic-profile
```

Inside the canonical development container, independently run the controlled
source check for either layout (or omit the layout suffix to run both):

```sh
go test -count=1 ./cmd/devcorator \
  -run '^TestMonorepoChildBuildPreservesOriginalPathBases/flat/' -v
go test -count=1 ./cmd/devcorator \
  -run '^TestMonorepoChildBuildPreservesOriginalPathBases/directory/' -v
```

Each layout checks `build` and `read-configuration` through a built wrapper and a
controlled native endpoint. Failures distinguish original build-path mapping,
caller/project identity, native argv translation, project/profile Feature decoys,
source/config/profile/lockfile preservation and disposable-state cleanup. These
checks create temporary source inputs only; they neither build an image nor run
Feature installation or lifecycle hooks. They preserve the Containerfile's COPY
instruction but do not observe an engine consuming its input bytes.

For actual CLI/Podman builds of both layouts, run the independently selectable
`MonorepoParentBuilds` slice in [native CLI verification](native-cli-verification.md).
It reads parent payload, child/final build content and profile marker bytes from
distinct native/wrapped targets, observes user/cwd/hooks and checks unchanged
sources and exact-ID lifecycle disposition. Controlled source success alone does
not establish that system proof.

### Broader checks

Inside the canonical development container, run source-only checks with:

```sh
go test -count=1 ./cmd/devcorator ./components/... ./architecture
```

These exercise read-only filesystem discovery, integrated pseudo-terminal selection
and cancellation, controlled native processes, settings, admission, profile composition,
source preservation and the component graph. Controlled pre/post engine observations
also exercise native labels, explicit/legacy lookup, duplicate returned-ID correlation,
fresh/reused/uncertain diagnostics, replacement and command-specific no-probe behavior.
These are source/process contracts, not real-engine reuse or installed-payload proof.
Use the focused [native CLI campaign](native-cli-verification.md) for real
wrapper/direct-native engine verification with synthetic inputs. Its selectable
`Reuse` group checks fresh and running/stopped histories, default/explicit/legacy
labels, workspace/config association, separate override roots, duplicate selection
and unique-match replacement. `CommandEffects` contrasts built/configured input
with existing instance IDs/images/installed bytes, and exercises exec streams/status/
TTY plus explicit setup/lifecycle writes. The remaining groups cover forwarding,
settings, additional Features and native graph behavior. These maintained checks
do not establish a broader engine/platform matrix or usefulness of a private profile.

`bash tests/host/verify.sh` builds the native process with development-container Go, runs independent
component/settings/process validation and architecture checks, then exercises synthetic installation,
all lifecycle phases, unchanged-container restart, explicit attach, required-hook
failure, auth omission/missing-secret/read-only behavior and source preservation.
It uses Feature-installed OpenCode for auth discovery, not a host substitute. Go tests
assert recorded event identities/order/recurrence and scan named Feature, build,
image/layer, argument and diagnostic artifact classes for known dummy bytes.
This is not a general secrets audit or proof of authenticated provider usefulness.
The focused `tests/profile-runtime/exercise.sh` check additionally proves local
Feature installation, lab initialization and native fresh/reuse. Run it inside
the canonical lab with `PROFILE_PROOF_DIR` naming a new, exclusively owned
directory beneath ignored `tests/output/`; it builds the native executable there
unless `PROFILE_BINARY` selects an already lab-built executable. Its
`target-project/.devcontainer` and `overlay-profiles/agent` fixtures are separate
from the development-lab definition. Registry and auth configuration are isolated,
not the developer's credentials.

The entry script compiles and launches `TestLocalProfileRuntime` and
`TestInterruptedTargetCleanup` from `tests/profile-runtime/`. The first owns real
local/OCI installation, absent-engine diagnostics, fresh/restart identity and
source preservation. The second interrupts a child Go scenario after it records
an exact running target ID, then independently verifies owned-target removal and
sentinel preservation. Both use `PROFILE_PROOF_DIR` and an externally supplied unique
`TEST_RUN_PREFIX`; the interruption group writes adjacent `-interruption` output.
Select either coherent group
with the entry script's `-test.run` argument. Go handles catchable interruption and
bounded cleanup; an uncatchable interruption still requires reconciling recorded IDs.
