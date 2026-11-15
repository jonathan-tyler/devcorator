# Application architecture

Devcorator exposes facility-independent help and a native `up` command for one
directory-selected Feature profile. Help requires no engine, network or external
CLI. Functional orchestration requires the installed Dev Container CLI and rootless
Podman; the distroless `runtime` image does not bundle those external facilities.
See [profile application](profile-application.md) for supported inputs and runtime auth.

## Ownership and dependencies

- `cmd/devcorator` owns help, argument/settings input, auth-name precedence,
  terminal rendering, diagnostics and process exit codes. It composes profiles
  explicitly as a driving adapter, not a business component. Static help needs
  neither a separate component nor configuration access.
- `components/profiles` owns profile validation, environment selection and the
  invariant that reuse is not an update. Its public `ProfilesComponent.Apply`
  returns the selected container and effective-state identities. Core owns source
  and runtime ports; filesystem, installed Dev Container CLI and Podman access stay
behind the component's construction boundary. No shared workflow model is needed.
- `internal/jsonc` owns only comment, string/escape and trailing-comma mechanics.
  It is a standard-library-only syntax module, not a component or shared kernel.
  Callers own I/O, object decoding, validation and diagnostics. Settings rejects
  commas without preceding values and redacts decoder diagnostics; profile loading
  retains its existing comma interpretation and contextual decoder errors. Do not
  use shared normalization to unify those distinct acceptance or diagnostic policies.

Keep one module. Consumers use component root packages, never sibling internals.
Core must not depend on infrastructure; components must not depend on commands.
Go enforces internal visibility and package cycles. `architecture/` checks the
remaining transitive dependency directions and collapsed component cycles using
the actual loaded package graph.
The current component graph has no sibling edges. When adding components, keep
their collapsed graph acyclic as well as their individual package graph.
Production imports are checked for the supported Linux/amd64 default build context;
new build tags/platforms require corresponding verification.

## Build and verification

The root Containerfile shares `build-base` between `development` and `build`.
The independent distroless `runtime` receives only the statically built executable
and runs as UID/GID 65532. It does not include external Dev Container tools for
native orchestration. The build-context allowlist includes only application
source, its module file and the existing environment probes, not examples,
verification fixtures, output, Git state or personal configuration.

Run `bash tests/host/verify.sh` on the supported rootless Podman host. The canonical
development container runs Go checks, component/process tests, explicit Feature
packaging/publication and target-sibling runtime assertions. No host Go or OpenCode
installation is needed. Runtime auth discovery uses the actual tools Feature.
Component tests and their controlled-tool fixtures live under `components/profiles`
and run independently of assembled output. CLI/settings cases stay with the command;
architecture policy stays under `architecture`. Live publication, lifecycle and
artifact-exclusion assertions stay with their broader interaction owner under `tests/`.
See [development environment](development-environment.md) for the separate
environment/socket/sibling verification entrypoint.
