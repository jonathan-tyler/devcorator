# Local agent payloads

`examples/profiles/agent/.devcontainer/` contains a native Feature selection and
its local sources. The profile's `devcontainer.json` has only `name` and
`features`; it is selection input, not a complete environment or an application
loader. Keep local references relative to that file and beneath `.devcontainer/`.
An environment consumer supplies its own base, user, workspace and runtime policy.
Native application is described in [Profile application](profile-application.md);
publication remains an explicit external CLI operation, not part of `up`.

## Tools and synthetic files

`tools-agent` supports Hummingbird Linux/amd64 builders with DNF and root during
Feature installation. It prefers `vim-minimal`, which provides Vim's `vi`, rather
than a Neovim replacement. Hummingbird also supplies CA certificates, curl,
tar/gzip. The builder's glibc provides the standalone OpenCode binary's dynamic
runtime libraries, exercised by actual startup. No Fedora supplemental repository
is required for this package set.
Package signatures remain enabled; package versions follow the configured
Hummingbird repository, not a locked RPM snapshot.

`tools-agent/release.env` is the explicit OpenCode release/build input. Updating it
requires selecting a stable major-1 release from the official upstream releases,
reviewing its Linux x64 glibc archive, and updating both archive and license hashes.
The installer never resolves `latest`. GitHub's asset SHA-256 detects mismatched
downloads; it is not independent publisher-signature verification. The versioned
MIT notice is installed alongside the binary under `/usr/local/share/licenses/`.

`dotfiles-agent` uses native `installsAfter` metadata to follow `tools-agent` even
though the selection lists dotfiles first. Both Features must be selected: soft
ordering does not install dependencies. Copying does not require either executable.
The dotfiles installer requires the
existing nonroot account's actual absolute home and refuses destination symlinks.
It deliberately overwrites `.vimrc` and `.config/devcorator/agent.conf` with
synthetic rendered bytes, owned by that user/group, with file mode `0644` and
configuration directory mode `0755`. These are not personal dotfiles, a renderer,
credential configuration, plugins, or a general dotfile synchronization service.
The minimal `vi` reads `.virc` by default; `.vimrc` is an overwrite/ownership sample,
not a claim that minimal `vi` loads that file automatically.

When publishing copies of these sources, change the dotfiles Feature's
`installsAfter` entry from `./tools-agent` to the tools Feature's fully qualified
OCI identity without its version, e.g., `registry.example/team/tools-agent`.
The native CLI matches distribution identities; a local path does not order a
published Feature. Keep the original local example unchanged when preparing
publication copies. There is no implicit dependency rewrite or publication in `up`.

## Verification

Run `bash tests/host/verify.sh` from a supported rootless Podman host.
Its development-container-only `tests/agent-features/verify.sh` supplies a pinned Hummingbird
core-runtime builder and real nonroot home around the unchanged native selection,
then uses actual CLI build/up/exec. It checks a functional Vim edit, exact OpenCode
version and help without provider authentication, dynamic runtime libraries,
synthetic overwrite bytes/hashes/ownership/modes, native ordering and invalid
installer inputs. Original jq/dotfile examples are separate and unchanged.

The fixture explicitly provides a bounded `1777` `/tmp` tmpfs. With CLI/Podman
Feature-layer materialization, `/tmp` can otherwise end up at `0755`, even when
an installer restores its mode. Environment consumers must supply a writable
temporary directory too; these Features do not repair the external engine/CLI.
The fixture uses no auth/home mounts or fixed ports. Its uniquely labelled
disposable containers/images are removed; shared images and unrelated subjects
are preserved. Raw logs stay beneath ignored `tests/output/`.

The development-container-only `tests/assembled-agent/exercise.sh` combines the disposable HTTPS
publication fixture with native `up` and real installed agent payloads. The host
bootstrap serializes these checks; callers must also serialize shared engine work.
It requires network access to
the pinned images and official OpenCode releases, and container Go builds the
native executable. It checks ordered installation, immutable resolution,
dotfiles-only cache reuse, an explicit release-input change, lifecycle recurrence,
runtime-only dummy auth and unchanged source/sentinel state. Initialization is observed
in the lab's CLI invocation context; subsequent lifecycle hooks run in target siblings.
The separate physical-host smoke proves initialization on the physical host. The development
container is stopped and retained; disposable registry/consumer/secret resources
are removed, while shared image/cache state is retained.

The entry script only compiles and launches the Go tests. `TestPublishedAgent` in
`tests/assembled-agent/exercise_test.go` owns the coherent published-agent scenario:
fresh readiness, restart/attach/failure, dotfiles and tools updates, then isolated
auth settings and read-only dummy delivery. Run that whole group with
`-test.run=^TestPublishedAgent$`; its phases depend on the preceding publications.
Go also owns direct target observations, bounded process execution and disposable
fixture cleanup. The lifecycle and artifact-exclusion assertions can still read
retained observations separately via `PROFILE_PROOF_DIR` when those inputs exist.
