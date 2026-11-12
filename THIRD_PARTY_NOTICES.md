# Third-party notices

`LICENSE.md` covers original Devcorator source and assets. It does not relicense
container images, RPM packages, the Go toolchain or standard library, or the Dev
Container CLI and its dependencies. Their upstream licenses and notices remain
applicable when those artifacts are built or used.

## Referenced materials and build dependencies

- `LICENSE.md` uses the standard [MIT license text](https://spdx.org/licenses/MIT.html)
  with the project's copyright holder and year substituted.
- `examples/features/` implements the [Feature specification](https://containers.dev/implementors/features/)
  and [local distribution rules](https://containers.dev/implementors/features-distribution/).
- `Containerfile`, `tests/features/fixture/target-project/.devcontainer/Containerfile` and
  `tests/profile-runtime/fixture/Containerfile` reference
  [Project Hummingbird images](https://hummingbird-project.io/), maintained by
  Red Hat/Project Hummingbird. Image labels, package licenses and upstream notices
  govern their contents; see the pinned images' RPM/SBOM inventories.
- `tests/publication/` contains synthetic Feature source and disposable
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
- `tests/profile-runtime/fixture/overlay-profiles/agent/devcontainer.json` references the published
  [Dev Containers Feature starter hello Feature](https://github.com/devcontainers/feature-starter/tree/main/src/hello).
  Its upstream source is MIT-licensed, copyright Microsoft Corporation; the
  [upstream license](https://github.com/devcontainers/feature-starter/blob/main/LICENSE)
  governs the fetched package. The fixture supplies a greeting option but does
  not copy or modify upstream source. The test observes the resolved OCI digest
  in its disposable lockfile and does not publish its fixture image.
- `examples/profiles/agent/.devcontainer/tools-agent/` downloads the official
  [OpenCode release](https://github.com/anomalyco/opencode/releases) selected by
  `release.env`, without modifying its binary. OpenCode's
  [MIT license](https://github.com/anomalyco/opencode/blob/v1.19.5/LICENSE),
  copyright (c) 2025 opencode, is hash-verified and installed in the image at
  `/usr/local/share/licenses/opencode/LICENSE`; no upstream binary/source is
  vendored here. Embedded dependencies retain their upstream licenses.
  The Feature also installs signed Hummingbird Vim/Git and Fedora 43 tool,
  English OCR-data and font RPMs through its `repositories/fedora.repo` selection.
  Their package license/notice files remain in the image; no RPM payloads or
  signing keys are vendored or relicensed here.
- `tests/agent-features/fixture/target-project/.devcontainer/Containerfile` references the same Hummingbird
  core-runtime builder family described above.

When adding third-party source or assets, inventory each affected repository
path, upstream origin, license, required attribution and material modifications
here, and retain the original notices alongside the included material.
