# Local Feature examples

`examples/features/tools` installs real jq using Hummingbird's signed x86_64 RPM
repository. It neither configures a fallback repository nor disables signature
checks. `examples/features/dotfiles` copies synthetic `target.files` (including
hidden files) into the Dev Container remote user's existing home, setting copied
paths' ownership to that user and primary group. It does not install an editor.
Use only trusted bundled files and a disposable home: these examples overwrite
matching destinations and are not a rollback or personal-dotfile management tool.

The metadata uses native `installsAfter` to order dotfiles after `./tools` when
both are selected. This is a soft dependency, not a product stage/profile model.
Both installers run as root during image construction, not on the host.

Local Features must be beneath a disposable workspace's `.devcontainer/` and
referenced relative to its `devcontainer.json`. Inside the development lab,
`bash tests/features/verify.sh`
copies the unchanged examples to that valid layout, using the pinned Hummingbird
core-runtime builder in `tests/features/fixture/`. The fixture creates a synthetic
nonroot user; it does not mount a home, socket or credentials. Its intentionally
reversed Feature declaration exercises metadata ordering. The runner proves jq
absent from the base, working afterward, byte-identical copied dotfiles and correct
home/ownership through CLI build/start/exec. It removes only its own disposable
workspace, container and image tags and preserves shared base images/caches.

Run `bash tests/host/verify.sh` on the physical host to enter the configured lab and
execute this container-only runner. The lab supplies the Dev Container CLI,
ShellCheck and jq and reaches rootless Podman through the physical-host socket.
It emits selected observations and logs under `tests/output/`.
Builds are serialized and resource bounded; check available host capacity before
invoking it alongside other work. The examples demonstrate Linux/amd64 only and
are not published registry Features.
