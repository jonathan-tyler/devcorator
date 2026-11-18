# Native profile application

Use the native executable on nonroot Linux/WSL amd64 with the installed Dev Container
CLI and rootless Podman:

```sh
devcorator up --config /absolute/project/.devcontainer/devcontainer.json \
  --profile /absolute/profile
```

Every forwarded operation admits only the exact Dev Container CLI version embedded in
the executable from `components/profiles/internal/core/devcontainer-version.txt`.
Missing, unreadable, malformed and unequal installed versions fail before engine
work or effective-state creation. Diagnostics name the required and observed
versions and how to install/select the required executable on `PATH`. Help remains
facility-independent. [Registry management](local-registry.md) does not use CLI admission.
See [CLI candidate verification](cli-compatibility.md) before evaluating another version.

The profile directory contains one JSONC `devcontainer.json` with required native
`features`, optional `name` and `image`, and optional boolean
`customizations.devcorator.portableOnly`. Unsupported fields, including build,
workspace, user and lifecycle settings, are rejected rather than merged. Feature
options remain native booleans, strings or option objects. Local references start
with `./` or `../` and resolve from the profile directory; OCI references are
resolved by the Dev Container CLI. There is no named-profile lookup, combination,
publication, generic configuration merge, shell command or credential synchronization.

## Commands and settings

The wrapper delegates the installed CLI's command surface, including Feature and
Template authoring, `build`, `exec`, `set-up`, `run-user-commands`, `outdated` and
`upgrade`. It does not maintain a command allowlist. Arguments retain their boundaries,
cwd, separators, native streams/JSON and exit/signal statuses; no shell is inserted.
Arguments after an `exec` child command are opaque to the wrapper. Top-level and
command help provide wrapper usage without reading settings or requiring tools;
use `devcontainer <command> --help` for detailed native options.

Profile selection and `--portable` apply only to `up`, `build` and
`read-configuration`. Explicit `--profile DIR` is caller-relative and bypasses only
profile picking, not mode/config selection or eligibility. These commands combine repeated `--additional-features`
JSON objects with the profile into one upstream object. Equal duplicate options
succeed; conflicting additional options reject, without merging option objects.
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

The first three defaults are shown above. Each immediate child directory of
`profilesDirectory` owns its `devcontainer.json`; collection discovery does not recurse.
Invalid or mode-ineligible entries produce stderr diagnostics. Zero eligible
profiles fails with setup guidance, never an overlay-free launch. One eligible profile
selects automatically; multiple require the built-in terminal picker or `--profile DIR`.
The picker displays name and path separately from its opaque selection identity.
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

For `up`, `build` and `read-configuration`, establish project versus portable mode
before filtering or picking profiles. Without an explicit mode/config, discover project
definitions recursively beneath cwd or `--workspace-folder`. Supported layouts are
`<P>/.devcontainer.json`, `<P>/.devcontainer/devcontainer.json` and
`<P>/.devcontainer/<name>/devcontainer.json`, including nested projects. The project
workspace P is not the config directory, caller cwd or in-container `workspaceFolder`.
Hidden and Git-ignored directories are included; Git metadata and directory
symlinks are not followed. Invalid or non-single-container candidates are reported
on stderr without hiding eligible alternatives. Discovery does not run hooks,
launch containers, stage overlays or write settings.

The configuration choices always include `.` for portable launch of caller cwd,
even when project definitions exist. With no valid project, portable is the sole
launch choice and selects automatically. Otherwise use the built-in terminal
picker on stdin/stderr, leaving stdout for native JSON. The picker
shows config and workspace paths as well as names, so duplicate names and spaces
do not lose identity. Ctrl-C or EOF cancels before launch and persists no last choice.
Without a terminal, disambiguate both launch and profile choices explicitly:

```sh
devcorator build --profile ./profile \
  --config './project/.devcontainer/named config/devcontainer.json'
```

Explicit `--config` (or native `--override-config`) bypasses discovery and the picker.
Its supported layout derives P; a nonstandard config requires `--workspace-folder`.
Explicit `--portable` also bypasses config picking; combining it with either config
flag is contradictory. Portable launch uses caller cwd, never the profile directory,
as its local workspace. It requires a usable profile `image`; there is no default image
or implicit profile build. A profile marked `portableOnly: true` cannot be applied
to a project, even explicitly; false or absent permits either mode.
An explicit workspace, including the native positional build workspace, overrides
derived P. Relative inputs resolve from caller cwd, before staging. Selection is
reported with the config and workspace paths on stderr, never native JSON stdout.
Lifecycle/exec, authoring, help and registry do not acquire profile/project pickers.
Cancelling either picker causes no launch, fallback, settings write or remembered choice.

Overlay operations preserve project definitions and lockfiles.
Build definitions retain their original Dockerfile/context paths; Compose files
retain their original paths. The focused native CLI campaign exercises image and
small single-container builds on rootless Podman on Linux/WSL amd64, including
parent-relative build inputs and separate host/container workspace paths. Compose
and a broader platform/engine matrix are not established by that campaign.

The CLI's local Feature containment rule requires a disposable effective workspace.
Only the selected local Feature trees and project lockfile are copied there. The
effective project configuration retains the project's image or final build result,
ignoring the profile image, and preserves workspace mount, user, hooks
and workspace substitutions. Initialization commands retain their original
workspace cwd and string/argv/parallel-object semantics in the CLI invocation
context: the physical host when invoked there, or the development container when
invoked inside the lab. Other lifecycle commands
run natively in the project's container workspace. Parallel object entries have
no promised ordering relative to each other.

Local source trees must contain regular files and directories, not symlinks or
special files. Project options take precedence over additional selections. The
application does not merge profile names into the project's definition.
Self-contained profiles may explicitly reference `./features/tools` and
`./features/dotfiles`, with copied rendered payloads under `features/dotfiles/home/`.
Directory names do not replace native `tools-agent`/`dotfiles-agent` IDs or their
native ordering. There is no directory discovery, renderer, home synchronizer or
warm-up Feature; OCI references need no local placeholders.
Native resolution writes only the disposable
lockfile, not the source lockfile. Image-based Feature builds use a component-local
Podman provider with a 512 MiB memory cap and one build job.

The native command's stdout/JSON is preserved. The component's Go `Apply` API
separately returns container, effective-state and reuse identities. Workspace/profile
canonical paths, selected source config path and portable-mode identity label the environment. An existing
environment without source-config identity is refused rather than implicitly adopted
or replaced by an explicit-profile selection. Engine labels identify retained
effective state for runtime tooling. Subsequent overlay `up` calls reuse that container
and its original effective state, not current local Feature changes. A different
secret binding or ambiguous container selection is rejected; there is no implicit
replacement or update. Keep effective state while the container exists. Failed
CLI creation/lifecycle returns nonzero and retains effective state for diagnosis;
a partially created container is not reported as a customized success.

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
forwarded operations. Profile/mode selection does not create a secret store or provision secrets.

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

Inside the canonical development container, run source-only checks with:

```sh
go test -count=1 ./cmd/devcorator ./components/... ./architecture
```

These exercise read-only filesystem discovery, integrated pseudo-terminal selection
and cancellation, controlled native processes, settings, admission, profile composition,
source preservation and the component graph. They do not establish successful real
CLI/Podman execution of the extended surface or real Feature deduplication, option/version
variants, hard/soft dependency cycles, installation or container lifecycle. Those
system seams need separate real-engine verification before release-readiness claims.
Portable image/user/cwd and local payload bytes/ownership, and project image/build
identity with native hooks, require actual nonroot runtime checks; controlled
selection/translation tests are not installation proof. Historical system runners
may need explicit `--config` selection now that `.` is always a launch choice;
use the focused [native CLI campaign](native-cli-verification.md) for synthetic
direct-versus-wrapped forwarding, settings, additional Features and graph checks.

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

The entry script compiles and launches the runtime groups in `tests/profile-runtime/`.
`TestLocalProfileRuntime` owns real
local/OCI installation, absent-engine diagnostics, fresh/restart identity and
source preservation. `TestInterruptedTargetCleanup` interrupts a child Go scenario after it records
an exact running target ID, then independently verifies owned-target removal and
sentinel preservation. Both use `PROFILE_PROOF_DIR` and an externally supplied unique
`TEST_RUN_PREFIX`; the interruption group writes adjacent `-interruption` output.
Select either coherent group
with the entry script's `-test.run` argument. Go handles catchable interruption and
bounded cleanup; an uncatchable interruption still requires reconciling recorded IDs.

For a registry-independent profile/project check, select `TestProfileModesRuntime`:

```sh
PROFILE_PROOF_DIR="$PWD/tests/output/unique-profile-check" \
TEST_RUN_PREFIX=unique-profile-check \
  bash tests/profile-runtime/exercise.sh -test.run '^TestProfileModesRuntime$'
```

Run this inside the canonical lab after acquiring any externally required engine
coordination lock. Choose a new output path and resource prefix for each invocation.
The group builds tiny contrasting profile and project images, a project Containerfile
with a relative copied resource, and a self-contained local tools/dotfiles profile.
It traverses actual `read-configuration`, `build` and fresh/reused `up` in both modes,
then independently inspects image/build content, workspace mounts, nonroot home
payload ownership and install-time ordering. Embedded terminal selection and no-effect
rejections use the same executable and admitted CLI. Source snapshots and an unrelated
synthetic sentinel guard preservation; exact owned targets are removed on cleanup.
Development-lab shutdown remains the host caller's separate responsibility.
The fixture's explicitly selected Podman provider adds unique names and CPU, memory,
process and no-new-privileges limits to its disposable targets. These are test safety
controls, not profile fields or an image-metadata `runArgs` contract.
