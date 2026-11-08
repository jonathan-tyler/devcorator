# Application architecture

Devcorator currently exposes application information only. The native executable
and the `runtime` image accept no arguments, `-h`, or `--help`; other arguments
are usage errors. Help requires no engine, network or external CLI. No environment
decoration command is implemented or advertised.

## Ownership and dependencies

- `components/application` is the supported application component surface.
  `ApplicationComponent.Describe` owns identity and available-capability meaning.
- Component policy lives in `internal/core`. `internal/infrastructure` is the
  component-local adapter location; it has no adapter or speculative port because
  application information currently has no external dependencies.
- `cmd/devcorator` composes the component explicitly and owns argument validation,
  terminal rendering, diagnostics and process exit codes. It is a driving adapter,
  not a business component.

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
future product behavior. The build-context allowlist includes only application
source, its module file and the existing environment probes, not examples,
verification fixtures, output, Git state or personal configuration.

Run `bash tests/verify.sh` on the supported rootless Podman host. It uses the
selected development container for Go checks/native process tests, checks the
actual runtime without mounts/network, and builds the local Feature fixture
through the installed Dev Container CLI. No host Go installation is needed.
See [development environment](development-environment.md) for the separate
environment/socket/sibling verification entrypoint.
