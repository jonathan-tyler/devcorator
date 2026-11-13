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
- `Containerfile` and `tests/features/fixture/Containerfile` reference
  [Project Hummingbird images](https://hummingbird-project.io/), maintained by
  Red Hat/Project Hummingbird. Image labels, package licenses and upstream notices
  govern their contents; see the pinned images' RPM/SBOM inventories.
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
- `applications/registry/Containerfile` references CNCF Distribution 3.1.2 via
  Red Hat/Project Hummingbird's Linux/amd64 image, pinned by its operative child
  manifest digest in that file. Distribution is upstream
  [Apache-2.0 licensed](https://github.com/distribution/distribution/blob/v3.1.2/LICENSE);
  the image's package licenses, notices and Red Hat image terms also apply.
  The Containerfile, `config.yml`, data-directory marker and context allowlist are
  original project build resources, embedded unchanged by `resources.go` into the
  native executable. No server binary or upstream source is vendored or bundled
  into the help runtime. Building the standalone image derives from the pinned
  upstream image and retains its filesystem notices; the project's MIT license
  does not relicense Distribution or the image's other contents.

When adding third-party source or assets, inventory each affected repository
path, upstream origin, license, required attribution and material modifications
here, and retain the original notices alongside the included material.
