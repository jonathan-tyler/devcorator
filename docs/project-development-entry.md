# Enter a customized project development environment

Use this route for a trusted local Linux/WSL amd64 checkout whose canonical Go
development environment needs an explicitly selected, published overlay profile. Bootstrap
the executable independently, launch with explicit inputs, then verify readiness
before entering the exact returned container. Successful `up` is not readiness.

## Bootstrap without an overlay profile

Follow [the canonical development setup](development-environment.md#prerequisites-and-usage)
using the standard host Dev Container CLI, not Devcorator. Save the bootstrap
container ID, configuration and canonical same-path checkout. Inside that
environment, build the selected committed source:

```bash
git status --porcelain=v1 --untracked-files=all
git rev-parse HEAD
go build -o tests/output/devcorator ./cmd/devcorator
go version -m tests/output/devcorator
sha256sum tests/output/devcorator
```

Require the intended source revision and inspect any dirty build metadata before
using the artifact. An ignored diagnostic artifact is not a clean release build.
Do not use the unproved customized route to obtain its own first executable.

## Select and launch deliberately

Prepare a trusted overlay profile using separately published tools and dotfiles Features;
see [overlay profile application](overlay-profile-application.md) and
[Feature publication](feature-publication.md). Use registry digest references in
the overlay profile's `features` map when reproducible consumer identity matters. Keep the
tools reference unchanged for a dotfiles-only update. The overlay profile adds Features
and optional explicit runtime mounts; the project's Containerfile, development
target, user, workspace and declared
engine facilities remain the project definition.

From the bootstrap environment, use absolute paths and the canonical config:

```bash
repo=$(git rev-parse --show-toplevel)
config=$repo/.devcontainer/devcontainer.json
overlay_profile=/absolute/path/to/trusted-overlay-profile
binary=$repo/tests/output/devcorator
```

Supply `DEV_UID`, `DEV_GID` and `DEV_PODMAN_SOCKET` for the canonical config's
substitutions. The socket value must be the **host-side source path**, not the
bootstrap container's `/run/podman/podman.sock` alias. Use the existing declared
socket only; never add credentials, broad host mounts or engine authority to make
a missing facility pass. Preserve the bootstrap environment's existing engine
connection independently of this build substitution.

Before `up`, inventory the actual lookup candidates, including stopped containers:

```bash
podman ps -aq --no-trunc \
  --filter "label=devcontainer.local_folder=$repo" \
  --filter "label=devcontainer.config_file=$config"
```

Account separately for legacy workspace-only candidates described in
[native reuse](overlay-profile-application.md#native-overlay-profile-application). If supplying
native `--id-label`, inventory that **complete exact label set** instead; include
the workspace and config constraints explicitly. Record initial ownership and
state. Multiple candidates, unexpected ownership or contradictory identity mean
stop before launch: resolve ownership/selection explicitly, without replacement,
cleanup or fallback. Absence is legitimate only for a deliberately new subject.
Do not assume a unique container name or image name is a lookup constraint.

After that preflight permits the intended launch:

```bash
"$binary" up --workspace-folder "$repo" --config "$config" \
  --overlay "$overlay_profile" --docker-path podman \
  --docker-compose-path /usr/bin/false > tests/output/customized-up.json
target=$(jq -er '.containerId' tests/output/customized-up.json)
```

## Readiness is separate from reuse

After `up`, repeat candidate inspection and correlate its full returned ID with
`podman inspect "$target"`. Require exactly the intended running subject, original
workspace/config labels, exact source-to-destination checkout mount, intended user
and declared read-only socket source. For wrapper-created subjects, retain and
inspect the effective config path recorded in labels; it must preserve the
canonical development build inputs. Reject missing or inconsistent identity.

Before ordinary entry, use independent exact-ID probes, e.g.,
`podman exec --user nonroot --workdir "$repo" "$target" …`, to check:

- canonical cwd, checkout revision, expected UID/GID and home;
- `go version`, `gopls version`, the admitted `devcontainer --version` and
  `dev-environment-check`;
- the selected profile's **installed** executable behavior, dotfiles bytes and
  other required facilities, not just its manifest or generated config;
- readable intended instructions/skills and permitted tools, plus writable normal
  result paths from that working directory, using safe synthetic inputs first.

Bind these probes to the actual task and profile requirements. A synthetic tool
and readable skill file do not establish harness authentication, model access,
private configuration or useful-work completion. Do not copy broad host/private
configuration or start another worker to manufacture readiness.

A native-created container can retain its exact ID when reused through Devcorator
and emit the expected warning while lacking every requested overlay profile facility.
Fail the route's entry gate in that case. Ordinary `up` intentionally retains
native reuse/duplicate semantics: it is not an installer update or readiness
validator. Correct the missing facility through an explicitly owned rebuild/new
subject workflow, not implicit replacement. A dotfiles-only fresh build should
change dotfiles bytes while reusing the installed tools; retained install receipts
and engine image-layer observations distinguish this from a manifest/cache message.

## Enter the verified exact ID

Only after the gate passes, use native exec semantics:

```bash
devcontainer exec --workspace-folder "$repo" --config "$config" \
  --docker-path podman --docker-compose-path /usr/bin/false \
  --container-id "$target" bash
```

Do not pass `--overlay` to `exec`, rediscover a target by name or treat exec as an
attach lifecycle. Repeat identity/readiness checks if the subject or inputs change.
Failure means no ordinary entry or host-side check fallback. Report the exact
missing input/facility; do not widen mounts or silently select another subject.

Track lifecycle ownership independently. From the host, stop and inspect every
development subject created/started exclusively for the session by exact ID,
including the bootstrap environment. Retain reusable state/images/caches and
unrelated subjects; disposable registry cleanup is not development shutdown proof.

## Maintained synthetic proof

The host verifier independently bootstraps the canonical environment, builds the
committed executable, publishes separate synthetic Features to an owned disposable
TLS registry, and applies immutable references to this actual project build path:

```bash
DEV_COORDINATION_FILE=/absolute/path/to/existing-file \
  bash tests/project-entry/host/verify.sh
```

It serializes heavy work with the supplied existing file, runs container-native
regressions, checks native reuse versus readiness, verifies exact-ID native entry,
and compares installed tools receipts and engine layers after a published
dotfiles-only update in a fresh subject. It also exercises ambiguity, wrong payload
and failed access without a worker launch. Synthetic access establishes only local
instruction/skill readability, tool execution and result writing. Logs and
provenance stay in ignored `tests/output/`; host shutdown evidence is separate
from registry disposal. This is not a private-profile or normal-use pilot claim.
