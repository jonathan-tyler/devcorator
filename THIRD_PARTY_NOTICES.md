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
- The development stage uses the upstream Dev Container CLI, gopls, development RPMs
  and the [upstream Node.js distribution](https://nodejs.org/en/download) with bundled
  npm. The Node.js archive is checksum-verified and retains its `LICENSE`, including
  third-party notices. These are environment tools, not copied project source or
  dependencies shipped with the application executable.
- `tests/profile-runtime/fixture/overlay-profiles/agent/devcontainer.json` references the published
  [Dev Containers Feature starter hello Feature](https://github.com/devcontainers/feature-starter/tree/main/src/hello).
  Its upstream source is MIT-licensed, copyright Microsoft Corporation; the
  [upstream license](https://github.com/devcontainers/feature-starter/blob/main/LICENSE)
  governs the fetched package. The fixture supplies a greeting option but does
  not copy or modify upstream source. The test observes the resolved OCI digest
  in its disposable lockfile and does not publish its fixture image.
- `examples/profiles/agent/features/tools/` downloads the official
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
- `registry/Containerfile` references CNCF Distribution 3.1.2 via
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

## Changelog maintenance example

- [Annotated changelog example](.agents/skills/keep-a-changelog/references/example-changelog.md)
  adapts [Keep a Changelog v1.1.0](https://github.com/olivierlacan/keep-a-changelog/blob/212c875f1c3b9d602638573cd8c85d555235c880/CHANGELOG.md).
  It preserves the `1.0.0` heading, two entries and comparison links, and
  adds a fictional pending entry and annotations. The accompanying
  [third-party notice](.agents/skills/keep-a-changelog/THIRD-PARTY-NOTICES.md)
  retains Olivier Lacan's copyright and the full MIT license text.

## Embedded picker and terminal tests

`go.mod` and `go.sum` pin the following unmodified Go modules. No upstream source
is vendored. The native executable links the picker, readline and system support;
the PTY module is used only by controlled terminal tests. Their notices below must
accompany distributed binaries, including the existing runtime notice bundle.

- `cmd/devcorator/picker.go` uses [manifoldco/promptui v0.9.0](https://github.com/manifoldco/promptui/tree/v0.9.0),
  BSD-3-Clause, copyright 2017 Arigato Machine Inc.; upstream `LICENSE.md`.
- The picker uses [chzyer/readline](https://github.com/chzyer/readline/tree/2972be24d48e)
  at `v0.0.0-20180603132655-2972be24d48e`, MIT, copyright 2015 Chzyer;
  upstream `LICENSE`.
- Readline uses [golang.org/x/sys](https://go.googlesource.com/sys/+/62eef0e2fa9b)
  at `v0.0.0-20181122145206-62eef0e2fa9b`, BSD-3-Clause,
  copyright 2009 The Go Authors; upstream `LICENSE` and `PATENTS` apply.
- `cmd/devcorator/project_selection_test.go` uses [creack/pty v1.1.24](https://github.com/creack/pty/tree/v1.1.24),
  MIT, copyright 2011 Keith Rarick; upstream `LICENSE`.

### promptui

BSD 3-Clause License

Copyright (c) 2017, Arigato Machine Inc.
All rights reserved.

Redistribution and use in source and binary forms, with or without
modification, are permitted provided that the following conditions are met:

* Redistributions of source code must retain the above copyright notice, this
  list of conditions and the following disclaimer.
* Redistributions in binary form must reproduce the above copyright notice,
  this list of conditions and the following disclaimer in the documentation
  and/or other materials provided with the distribution.
* Neither the name of the copyright holder nor the names of its
  contributors may be used to endorse or promote products derived from
  this software without specific prior written permission.

THIS SOFTWARE IS PROVIDED BY THE COPYRIGHT HOLDERS AND CONTRIBUTORS "AS IS"
AND ANY EXPRESS OR IMPLIED WARRANTIES, INCLUDING, BUT NOT LIMITED TO, THE
IMPLIED WARRANTIES OF MERCHANTABILITY AND FITNESS FOR A PARTICULAR PURPOSE ARE
DISCLAIMED. IN NO EVENT SHALL THE COPYRIGHT HOLDER OR CONTRIBUTORS BE LIABLE
FOR ANY DIRECT, INDIRECT, INCIDENTAL, SPECIAL, EXEMPLARY, OR CONSEQUENTIAL
DAMAGES (INCLUDING, BUT NOT LIMITED TO, PROCUREMENT OF SUBSTITUTE GOODS OR
SERVICES; LOSS OF USE, DATA, OR PROFITS; OR BUSINESS INTERRUPTION) HOWEVER
CAUSED AND ON ANY THEORY OF LIABILITY, WHETHER IN CONTRACT, STRICT LIABILITY,
OR TORT (INCLUDING NEGLIGENCE OR OTHERWISE) ARISING IN ANY WAY OUT OF THE USE
OF THIS SOFTWARE, EVEN IF ADVISED OF THE POSSIBILITY OF SUCH DAMAGE.

### readline

The MIT License (MIT)

Copyright (c) 2015 Chzyer

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE.

### Go system support

Copyright (c) 2009 The Go Authors. All rights reserved.

Redistribution and use in source and binary forms, with or without
modification, are permitted provided that the following conditions are
met:

   * Redistributions of source code must retain the above copyright
notice, this list of conditions and the following disclaimer.
   * Redistributions in binary form must reproduce the above
copyright notice, this list of conditions and the following disclaimer
in the documentation and/or other materials provided with the
distribution.
   * Neither the name of Google Inc. nor the names of its
contributors may be used to endorse or promote products derived from
this software without specific prior written permission.

THIS SOFTWARE IS PROVIDED BY THE COPYRIGHT HOLDERS AND CONTRIBUTORS
"AS IS" AND ANY EXPRESS OR IMPLIED WARRANTIES, INCLUDING, BUT NOT
LIMITED TO, THE IMPLIED WARRANTIES OF MERCHANTABILITY AND FITNESS FOR
A PARTICULAR PURPOSE ARE DISCLAIMED. IN NO EVENT SHALL THE COPYRIGHT
OWNER OR CONTRIBUTORS BE LIABLE FOR ANY DIRECT, INDIRECT, INCIDENTAL,
SPECIAL, EXEMPLARY, OR CONSEQUENTIAL DAMAGES (INCLUDING, BUT NOT
LIMITED TO, PROCUREMENT OF SUBSTITUTE GOODS OR SERVICES; LOSS OF USE,
DATA, OR PROFITS; OR BUSINESS INTERRUPTION) HOWEVER CAUSED AND ON ANY
THEORY OF LIABILITY, WHETHER IN CONTRACT, STRICT LIABILITY, OR TORT
(INCLUDING NEGLIGENCE OR OTHERWISE) ARISING IN ANY WAY OUT OF THE USE
OF THIS SOFTWARE, EVEN IF ADVISED OF THE POSSIBILITY OF SUCH DAMAGE.

### PTY test dependency

Copyright (c) 2011 Keith Rarick

Permission is hereby granted, free of charge, to any person
obtaining a copy of this software and associated
documentation files (the "Software"), to deal in the
Software without restriction, including without limitation
the rights to use, copy, modify, merge, publish, distribute,
sublicense, and/or sell copies of the Software, and to
permit persons to whom the Software is furnished to do so,
subject to the following conditions:

The above copyright notice and this permission notice shall
be included in all copies or substantial portions of the
Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY
KIND, EXPRESS OR IMPLIED, INCLUDING BUT NOT LIMITED TO THE
WARRANTIES OF MERCHANTABILITY, FITNESS FOR A PARTICULAR
PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE AUTHORS
OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR
OTHER LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR
OTHERWISE, ARISING FROM, OUT OF OR IN CONNECTION WITH THE
SOFTWARE OR THE USE OR OTHER DEALINGS IN THE SOFTWARE.

When adding third-party source or assets, inventory each affected repository
path, upstream origin, license, required attribution and material modifications
here, and retain the original notices alongside the included material.
