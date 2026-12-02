# Application architecture

Devcorator exposes facility-independent help, native Dev Container CLI forwarding,
optional overlay profile application for `up`, `build`, `read-configuration` and `run`,
workspace container lifecycle, fresh command environments, and local registry management. Help requires no
engine, network or external CLI. Native orchestration requires the installed Dev
Container CLI and rootless Podman; direct workspace list/stop/down require only
the runtime. The distroless `runtime` image does not bundle those external facilities.
See [overlay profile application](overlay-profile-application.md) for supported inputs and runtime auth.

## Ownership and dependencies

- `cmd/devcorator` owns help, argument/settings input, auth-name precedence,
  opt-in selection, terminal rendering, diagnostics and process exit codes. It
  explicitly composes component roots as a driving adapter. Static help needs
  neither a separate component nor configuration access.
- `components/overlayprofiles` owns overlay profile collection/schema and path policy,
  customization-only validation, environment selection and the
  invariant that reuse is not an update. Its public `OverlayProfilesComponent.Apply`
  returns the selected container and effective-state identities; the native command
  streams upstream JSON instead. The public preparation surface stages disposable
  definitions for build/inspection without selecting runtime auth. Core owns source
  and runtime ports and customization-only validation; collection filesystem interpretation,
  installed Dev Container CLI and Podman access stay
  behind the component's construction boundary. No shared workflow model is needed.
- `components/registry` exposes named `Build`, `Start`, `Stop` and `Status` operations.
  The CLI selects the operation; the component's local core
  owns instance identity, ownership/refusal policy, image adoption and readiness
  orchestration, with engine and readiness ports. Its infrastructure implements
  Podman, temporary build-context materialization and loopback HTTP probes.
- `components/lifecycle` owns inspected primary workspace/config identity,
  eligible instance sets, exact-ID revalidation and safe stop/removal. Its public
  root exposes inventory, operation-specific candidates, stop/down and exact-ID
  exec validation; runtime process access stays in local infrastructure.
  The CLI maps settings and selectors,
  renders table/JSON and picker choices, and forwards native exec to the validated
  ID. The CLI owns no destructive policy. For `run`, lifecycle owns the invocation
  label, exact-ID verification, and reconciliation of partial starts and cleanup.
  The overlay profiles component owns native launch preparation; the CLI
  composes both roots and forwards the child process.
  See [workspace containers](workspace-containers.md).
- Root `registry/` is an independently buildable Distribution application.
  It has no dependency on Go management. An embedded resource package delivers
  that same build context to the native executable; the registry adapter consumes
  it without discovering a source checkout.
- `internal/jsonc` owns only comment, string/escape and trailing-comma mechanics.
  It is a standard-library-only syntax module, not a component or shared kernel.
  Callers own I/O, object decoding, validation and diagnostics. Settings rejects
  commas without preceding values and redacts decoder diagnostics; overlay profile loading
  retains its existing comma interpretation and contextual decoder errors. Do not
  use shared normalization to unify those distinct acceptance or diagnostic policies.

Keep one module. Consumers use component root packages, never sibling internals.
Core must not depend on infrastructure; components must not depend on commands.
Go enforces internal visibility and package cycles. `architecture/` checks the
remaining transitive dependency directions and collapsed component cycles using
the actual loaded package graph.
The overlay profiles, registry and lifecycle components have no sibling edges.
When adding components, keep their collapsed graph acyclic as well as their
individual package graph.
Production imports are checked for the supported Linux/amd64 default build context;
new build tags/platforms require corresponding verification.

## Build and verification

The root Containerfile shares `build-base` between `development` and `build`.
The `build` stage and the default Dev Container use the same
[application compilation procedure](development-environment.md#compile-the-application).
The independent distroless `runtime` receives the statically built executable and
its license material and runs as UID/GID 65532. It does not include external Dev
Container tools for product orchestration. Registry commands diagnose missing
Podman; they do not turn the help image into an engine-enabled environment. The
build-context allowlist includes application source and required build resources,
not examples, verification fixtures, output, Git state or personal configuration.

Run `bash tests/host/verify.sh` on the supported rootless Podman host. The canonical
development container runs Go checks, component/process tests, explicit Feature
packaging/publication and target-sibling runtime assertions. No host Go or OpenCode
installation is needed. Runtime auth discovery uses the actual tools Feature.
Component tests and their controlled-tool fixtures live under `components/overlayprofiles`
and run independently of assembled output. CLI/settings cases stay with the command;
architecture policy stays under `architecture`. Live publication, lifecycle and
artifact-exclusion assertions stay with their broader interaction owner under `tests/`.
See [development environment](development-environment.md) for the separate
environment/socket/sibling verification entrypoint.

Run `bash tests/registry/verify.sh` on the host for real registry lifecycle,
source-free delivery and shared-loopback Feature interoperability. Select `native`
or `client` to run either seam independently. These checks use disposable resources
and retain their stopped development lab; see [local registry](local-registry.md).
