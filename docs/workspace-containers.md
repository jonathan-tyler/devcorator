# Workspace containers

Use `list`, `stop`, `down` and `exec` to inspect or act on one existing
single-container workspace. These commands do not create an environment, install
overlay profiles, select an overlay profile, or remember a previous choice.

```console
devcorator list --json
devcorator list --workspace-folder /absolute/checkout --all
devcorator stop --container-id <full-id>
devcorator stop --pick
devcorator down --workspace-folder /absolute/checkout --config /absolute/config.json
devcorator exec --container-id <full-id> -- sh -c 'printf "%s\n" "$HOME"'
```

## Inventory and identity

By default, `list` selects the caller's current directory itself. It does not
search parent directories or nested projects. `--workspace-folder` selects a
different exact workspace without reading or picking configuration files.
Only running containers appear unless `--all` is supplied. An empty inventory
succeeds; JSON output is `[]`.

The human table shows full ID, name, state, workspace and config. `--json` emits
an array with string fields `id`, `name`, `state`, `workspaceFolder` and a
string-or-null `configFile`. Diagnostics and terminal UI use stderr, not JSON
stdout. A missing config is shown as `unknown` in the table and `null` in JSON.

Identity comes from inspected primary metadata: `devcontainer.local_folder`,
`devcontainer.config_file` for native-created subjects, and
`devcorator.source-config` for wrapped subjects. Wrapped effective-config paths
are temporary execution state, not original config identity. Conflicting or
nonabsolute identity metadata is not silently adopted. A verified workspace
without original config metadata remains visible but requires a deliberate
`--container-id` for an action. No verified primary workspace means no listing
match, even if a name, image or incidental bind mount resembles the checkout.

Workspace, config and instance are different identities: one config may be used
by several workspaces, and identical workspace/config labels may belong to
several distinct container IDs. Names are presentation, not selection keys.
Selectors are absolute, lexically normalized host paths; use the same canonical
checkout paths used at creation, not interchangeable symlink aliases.

## Selection and actions

Actions accept `--workspace-folder`, `--config` and `--container-id`. Every
supplied selector must agree with inspected metadata. An explicit ID must be the
full runtime ID, not a name or abbreviated prefix; it does not bypass consistency
checks. With no selectors, actions use the caller's current directory. Config
alone can match across workspaces; ID alone does not implicitly add the caller's
workspace. Repeated contradictory selectors fail. For native `exec`, a supplied
`--override-config` is also an original-config selector and must agree with any
`--config`; it is not permission to change the running environment's identity.

No eligible match fails with a diagnostic. One match is selected directly.
Several matches fail without interaction unless `--pick` explicitly opts in.
Terminal presence alone never opens a picker. For scripts, supply explicit
selectors such as `--container-id` to resolve ambiguity. `--pick` requires both
stdin and stderr terminals, and opens UI only for unresolved choices; a single
match or an explicit ID needs no picker. `list` does not accept `--pick`.
The picker displays each instance's ID/name/state/workspace/config; even
duplicate names and identical label sets remain distinct choices. Canceling has
no effect. The selected exact ID is inspected again before action. If it has
disappeared or its identity/state changed, the command fails without choosing a
replacement. Runtime state can still change after inspection; a runtime error
is returned rather than retrying against another instance.

- `stop` selects a running instance and retains it after stopping. Only an
  explicit ID permits an already-stopped no-op success, with an unchanged message.
- `down` can select a running or stopped instance. It stops a running selection,
  reinspects it, then removes that exact ID without force or volume removal.
  It requests no image, network, volume, unrelated-container, prune or Compose
  teardown operation. A stop followed by failed revalidation/removal can leave
  the selected container stopped; inspect it before retrying.
- `exec [OPTIONS] COMMAND [ARGS...]` requires a running selection. The wrapper
  validates identity, then forwards the admitted native CLI an exact
  `--container-id`; it does not perform a native label-based first-match lookup.
  Wrapper `--pick` is consumed only before the child command or `--`; child
  `--pick` and selector-looking arguments stay opaque. Native streams, exit
  status, signals and terminal descriptors are preserved. Wrapper selectors and
  provider options precede the child. Native `--id-label` is not a supported
  action selector; use workspace/config/full-ID selection instead.

Engine and Compose-provider settings use the ordinary `dockerPath` and
`dockerComposePath` defaults, with explicit native-path options taking precedence.
List/stop/down use the runtime directly and do not require the Dev Container CLI.
Exec applies the [CLI compatibility policy](cli-compatibility.md) before runtime
inspection. The supported engine is rootless Podman; configurable paths do not
establish tested Docker, Compose or platform support.

## Fresh command environments

Use `run` to start a new container for one command, rather than selecting an
existing workspace container:

```console
devcorator run --rm --workspace-folder /absolute/checkout -- make test
devcorator run --config /absolute/checkout/.devcontainer.json -- printf '%s\n' --help
```

Put all child arguments after `--`. Devcorator does not add a shell. Use the
ordinary native configuration selectors and runtime settings, or pass
`--overlay DIR` to apply an [overlay profile](overlay-profile-application.md) to the
ordinary definition. `--pick` requires stdin and stderr terminals and resolves the
project configuration before the overlay profile; canceling does not launch anything.

Each run has its own identity, separate from ordinary workspace selection. A
fixed Podman name already in use fails; the run does not take over the existing
container. When the command exits, even with a nonzero status, Devcorator stops
its container and retains it unless `--rm` is set. `--rm` removes the stopped
container, not volumes or files written through writable mounts. Read-only mounts
retain their native access mode. Use a disposable workspace or a read-only mount
where writes must not reach the source.

If cleanup fails or Devcorator is forcibly interrupted, list candidates and
inspect the full ID before taking action. Match the `devcorator.run` label and
workspace mount to your invocation. If you cannot distinguish your instance
from other runs, leave it alone. Do not act on names or remove every match.

```console
podman ps -a --no-trunc --filter label=devcorator.run
podman inspect <full-id>
podman stop <full-id>
podman rm <full-id>
```

Stop only if the confirmed container is still running, and remove it only if
you no longer need its writable layer. A cleanup error is reported separately
and does not replace a failing command status.

Run supports single-container image and build definitions on rootless Podman,
not Compose. Devcorator owns the native identity, replacement and removal
options. Without customization it uses an existing lock read-only and does not
generate a source lock. A customized definition uses a staged copy.

## Verification boundary

Run `go test -count=1 ./...` inside the canonical development environment for
controlled runtime-adapter, native-process, picker/PTY, settings and architecture
checks. These tests observe requested operations and synthetic state transitions.
They do not establish real-engine label production or resource preservation.

Run the opt-in live suite inside the canonical development environment with its
existing rootless Podman connection:

```bash
export LIFECYCLE_OWNER="workspace-lifecycle-$(date -u +%Y%m%d%H%M%S)-$$"
export LIFECYCLE_OUTPUT="$PWD/tests/output/$LIFECYCLE_OWNER"
bash tests/workspace-lifecycle/exercise.sh
```

Use a new output path and unique owner for every invocation. Add
`-test.run='TestWorkspaceLifecycle/Inventory'` (or `Selectors`, `Actions`, `Exec`,
`Terminal`, `Providers`) to run a focused group independently. The caller must serialize
engine-heavy work, establish development-lab ownership before entry, and stop
its exclusively started lab by saved exact ID from the host afterward; see
[development environment](development-environment.md).

The suite builds the small existing core-runtime fixture, creates native and
wrapped subjects, and separately inspects exact IDs, labels and state. It covers
workspace scope, unknown config, duplicate labels, selector intersections,
terminal selection/cancellation, disappeared selection, exec and single-target
stop/down. Scenario-local data-volume bytes, resource identities and unrelated
running/stopped sentinels are checked before fixture disposition. Product actions
never perform fixture cleanup. Cleanup removes only recorded, ownership-checked
disposable IDs and their scenario-local volume/network; the fixture tag is
untagged without pruning shared image/cache storage. Generated command records,
separate streams, terminal transcripts and snapshots remain beneath the supplied
output path. Targets receive no engine socket or private configuration.
