# Third-party notices

`LICENSE.md` covers original Devcorator source and assets. It does not relicense
container images, RPM packages, the Go toolchain or standard library, or the Dev
Container CLI and its dependencies. Their upstream licenses and notices remain
applicable when those artifacts are built or used.

## Included source and assets

No third-party source files or assets are vendored in this checkout. The Go code,
shell scripts, Feature metadata and synthetic configuration are original project
work. There are therefore no included third-party source/asset paths requiring
an attribution or modification entry.

## Referenced materials and build dependencies

- `LICENSE.md` uses the standard [MIT license text](https://spdx.org/licenses/MIT.html)
  with the project's copyright holder and year substituted.
- `examples/features/` implements the [Feature specification](https://containers.dev/implementors/features/)
  and [local distribution rules](https://containers.dev/implementors/features-distribution/).
  No starter/sample repository code or assets are included.
- `Containerfile`, `tests/features/fixture/Containerfile` and
  `tests/profiles/fixture/Containerfile` reference
  [Project Hummingbird images](https://hummingbird-project.io/), maintained by
  Red Hat/Project Hummingbird. Image labels, package licenses and upstream notices
  govern their contents; see the pinned images' RPM/SBOM inventories.
- `tests/publication/` contains original synthetic Feature source and disposable
  registry checks implementing the same native Feature distribution contract.
  Its registry fixture references Hummingbird Distribution; the payload build
  reuses the accepted Hummingbird core-runtime base. These images are not
  vendored or relicensed, and their upstream image/package notices still apply.
- The compiled application uses the [Go standard library](https://go.dev/LICENSE),
  under Go's BSD-style license. The toolchain's own license and third-party
  notices apply to its runtime code linked into the executable; this is not
  vendored Go source or a claim that MIT relicenses Go. The runtime image preserves
  the toolchain's `LICENSE` and `PATENTS` under `/usr/share/licenses/go/` and project
  notices under `/usr/share/licenses/devcorator/`.
- `examples/features/tools/install.sh` installs upstream jq and its dependencies
  from Hummingbird's signed RPM repository. Their package license/notice files
  remain in the Feature image; no jq source or binary is checked in here.
- `.devcontainer/` uses the upstream Dev Container CLI, gopls and development RPMs.
  These are environment tools, not copied project source. Installation does not
  transfer their copyright to this project.
- `tests/profiles/fixture/profile/devcontainer.json` references the published
  [Dev Containers Feature starter hello Feature](https://github.com/devcontainers/feature-starter/tree/main/src/hello).
  Its upstream source is MIT-licensed, copyright Microsoft Corporation; the
  [upstream license](https://github.com/devcontainers/feature-starter/blob/main/LICENSE)
  governs the fetched package. The fixture supplies a greeting option but does
  not copy or modify upstream source. The test observes the resolved OCI digest
  in its disposable lockfile and does not publish its fixture image.
- `tests/profiles/verify.sh` binds the developer-installed OpenCode executable
  read-only into a disposable synthetic runtime for credential discovery. The
  executable remains an external test tool, not a bundled or redistributed asset.
- `examples/profiles/agent/.devcontainer/agent-tools/` downloads the official
  [OpenCode release](https://github.com/anomalyco/opencode/releases) selected by
  `release.env`, without modifying its binary. OpenCode's
  [MIT license](https://github.com/anomalyco/opencode/blob/v1.19.5/LICENSE),
  copyright (c) 2025 opencode, is hash-verified and installed in the image at
  `/usr/local/share/licenses/opencode/LICENSE`; no upstream binary/source is
  vendored here. Embedded dependencies retain their upstream licenses.
  The Feature also installs signed Hummingbird Vim and prerequisite RPMs; their
  package license/notice files remain in the image.
- `tests/agent-features/fixture/Containerfile` references the same Hummingbird
  core-runtime builder family described above. The agent selection, installers
  and synthetic configuration are original project work, not copied upstream
  Feature source.

When adding third-party source or assets, inventory each affected repository
path, upstream origin, license, required attribution and material modifications
here, and retain the original notices alongside the included material.
