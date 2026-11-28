# Local agent payloads

`examples/profiles/agent/` contains a native Feature selection and
its local sources. The profile's `devcontainer.json` has only `name` and
`features`; it is selection input, not a complete environment or an application
loader. Keep local references relative to that file, under `features/tools` and
`features/dotfiles`. The directories contain native Feature metadata and installers;
their metadata IDs remain `tools-agent` and `dotfiles-agent`.
An environment consumer supplies its own base, user, workspace and runtime policy.
Native application is described in [Overlay profile application](overlay-profile-application.md);
publication remains an explicit external CLI operation, not part of `up`.

## Tools and synthetic files

`tools-agent` supports the tested nonroot Linux/amd64 Hummingbird/Fedora family
with DNF and root during Feature installation. It installs Zsh, Tesseract,
ImageMagick, Git and Delta, and prefers `vim-minimal`, which provides Vim's `vi`, rather
than a Neovim replacement. Hummingbird also supplies CA certificates, curl,
tar/gzip. The builder's glibc provides the standalone OpenCode binary's dynamic
runtime libraries, exercised by actual startup. No Fedora supplemental repository
is needed for Vim. The Feature's source-controlled Fedora 43 repositories supply
the additional tools absent from Hummingbird. They have lower priority than the
consumer's default repositories, retain TLS and RPM signature checking, and are
used for this transaction only, not installed into the target's repository settings.
The Fedora 43 key's fingerprint is `C6E7 F081 CF80 E131 4667 6E88 829B 6066 3164 5531`;
verify it against [Fedora's signing-key page](https://fedoraproject.org/security).
English OCR data and a minimal DejaVu font allow a synthetic image-to-text check.
Package signatures remain enabled; package versions follow the configured
Hummingbird repository, not a locked RPM snapshot.

`features/tools/release.env` is the explicit OpenCode release/build input. Updating it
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
`installsAfter` entry from `./features/tools` to the tools Feature's fully qualified
OCI identity without its version, e.g., `registry.example/team/tools-agent`.
The native CLI matches distribution identities; a local path does not order a
published Feature. Keep the original local example unchanged when preparing
publication copies. There is no implicit dependency rewrite or publication in `up`.

## Missing-only local setup

Select an existing configuration root with the host-only
[named workspace selector](development-environment.md#named-profile-workspaces).
Use `$XDG_CONFIG_HOME/devcorator`, falling back to `~/.config/devcorator`, for a
normal local installation. For synthetic checks, explicitly select an owned
directory below ignored `tests/output/` instead; never select personal data.
The selector does not create directories or install profiles.

Inside the named authoring lab, seed the explicitly mounted root:

```bash
bash examples/profiles/agent/setup.sh "$XDG_CONFIG_HOME/devcorator"
```

This copies the native selection and its local Feature/rendered resources to
`overlay-profiles/agent/`, creating an empty `config.jsonc` only when missing. Existing
settings, including unknown keys and external profile-directory preferences,
and unrelated profiles stay unchanged. Different existing intended resources or
destination links fail before copying; inspect and reconcile them yourself rather
than using this helper as an updater. Identical resources permit a repeat run.
Select this seeded directory explicitly with `--overlay`, as shown below. The
CLI's `--pick` default collection is `overlay-profiles/` beside `config.jsonc`;
the seed helper does not change `overlayProfilesDirectory`. Keep the local
Feature trees beside the overlay profile's `devcontainer.json`.

The installed layout is self-contained beneath the selected configuration root:

```text
config.jsonc
overlay-profiles/agent/
  devcontainer.json
  features/
    tools/                       # Metadata, installer, release and repositories
    dotfiles/                    # Metadata and installer
      home/
        .vimrc
        .config/devcorator/agent.conf
```

For externally prepared dotfiles, copy the home-relative payload into
`overlay-profiles/agent/features/dotfiles/home/`. No particular renderer is required. The
bounded installer copies the two sample paths shown above; it does not discover
or synchronize arbitrary files. Setup seeds synthetic samples only and refuses
different existing resources; it does not inspect, populate or migrate private
configuration. OCI-supplied Features need no placeholder local directories.

Build and invoke the native executable inside the authoring lab:

```bash
go build -o tests/output/devcorator ./cmd/devcorator
tests/output/devcorator up --workspace-folder /absolute/target-project \
  --overlay "$XDG_CONFIG_HOME/devcorator/overlay-profiles/agent"
```

Only the target sibling receives these Features. Neither named lab is overlaid.
No auth is needed for the synthetic checks; optional runtime auth remains a
name-only `authSecret` setting, never a credential file in these resources.
Rendered samples are stable external inputs, not a renderer or live synchronization.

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

For focused native application from the named authoring lab, build the executable
as above, then run `tests/agent-profile/exercise.sh` with explicit `OVERLAY_PROFILE_BINARY`,
`AGENT_CONFIG_ROOT=/home/nonroot/.config/devcorator` and a new owned
`AGENT_PROOF_DIR` below the checkout's `tests/output/` (basename beginning with
`devcorator-`). Use synthetic configuration only. Serialize this engine-heavy
operation using the approved existing coordination-file mount when shared.
The check applies the profile with the real executable, checks target tools,
shell/Git/OCR behavior, rendered bytes and source preservation, and removes only
its disposable target/sentinel. It retains shared images/cache and does not own
the surrounding development lab's shutdown; the host caller must stop and
independently inspect its exact ID.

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
retained observations separately via `OVERLAY_PROFILE_PROOF_DIR` when those inputs exist.
