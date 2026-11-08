# Native profile application

Use the native executable on nonroot Linux/WSL amd64 with the installed Dev Container
CLI and rootless Podman:

```sh
devcorator up --workspace-folder /absolute/project --profile /absolute/profile
devcorator up --workspace-folder /absolute/project --profile /absolute/profile \
  --auth-secret existing-podman-secret-name
```

The profile directory contains one JSONC `devcontainer.json` with required native
`features` and optional `name`. Other top-level properties are rejected. Feature
options remain native booleans, strings or option objects. Local references start
with `./` or `../` and resolve from the profile directory; OCI references are
resolved by the Dev Container CLI. There is no profile lookup, combination,
publication, generic configuration merge, shell command or credential synchronization.

## Source and environment identity

Image-based projects use `.devcontainer/devcontainer.json` or `.devcontainer.json`.
Compose and build-based projects are rejected. The verified runtime is a pinned
Hummingbird core-runtime builder image with a declared nonroot user and real home;
other engines, platforms, SELinux arrangements and arbitrary users are not verified.

The CLI's local Feature containment rule requires a disposable effective workspace.
Only the selected local Feature trees and project lockfile are copied there. The
effective configuration retains the project's image, workspace mount, user, hooks
and workspace substitutions. Host initialization commands retain their original
workspace cwd and string/argv/parallel-object semantics. Other lifecycle commands
run natively in the project's container workspace. Parallel object entries have
no promised ordering relative to each other.

Local source trees must contain regular files and directories, not symlinks or
special files. Duplicate project/profile OCI selections are rejected instead of
overwriting the project's options. The application does not merge profile names
into the project's definition. Native resolution writes only the disposable
lockfile, not the source lockfile. Image-based Feature builds use a component-local
Podman provider with a 512 MiB memory cap and one build job.

Successful output is JSON containing `containerId`, the original `workspaceFolder`,
`effectiveWorkspace`, `effectiveConfig` and `reused`. Workspace/profile canonical
paths label the selected environment. Subsequent `up` calls reuse that container
and its original effective state, not current local Feature changes. A different
secret binding or ambiguous container selection is rejected; there is no implicit
replacement or update. Keep effective state while the container exists. Failed
CLI creation/lifecycle returns nonzero and retains effective state for diagnosis;
a partially created container is not reported as a customized success.

To exercise an explicit attach lifecycle with the recorded CLI, use its
`run-user-commands` operation against the returned effective workspace/config and
container ID. `exec` does not itself establish an attach event.

## Runtime auth

Omitting `--auth-secret` adds no auth binding. Supplying it names an existing Podman
secret; it never supplies credential bytes or reads host auth. The supported account
must be declared, have consistent image/project `HOME`, and use
`updateRemoteUserUID: false`. The auth target is
`$XDG_DATA_HOME/opencode/auth.json`, falling back to
`$HOME/.local/share/opencode/auth.json`. A configured data directory must be a
concrete path beneath that user's home.

Podman mounts the secret with that account's UID/GID and mode `0400`. Runtime-only
preparation makes the data-directory ancestors beneath the home user-owned and
mode `0700`, before native lifecycle hooks run. No credential content is copied
into a Feature, build context or image. This is read-only application use, not a
refresh broker: an application write or refresh can fail and is not repaired by
host synchronization. Do not use the test suite with real credentials; it creates
and removes only its own generated dummy secret.

## Verification

`bash tests/verify.sh` builds the native process with container Go, runs process
validation and architecture checks, then exercises synthetic profile installation,
all lifecycle phases, unchanged-container restart, explicit attach, required-hook
failure, auth omission/missing-secret/read-only behavior and source preservation.
It uses the host-installed OpenCode executable for auth discovery only. Go tests
assert recorded event identities/order/recurrence and scan named Feature, build,
image/layer, argument and diagnostic artifact classes for known dummy bytes.
This is not a general secrets audit or proof of authenticated provider usefulness.
The small public hello Feature exercises OCI selection/options alongside the
independent local Feature; its disposable lock records the resolved digest and
remains unchanged on reuse. Registry configuration for this fixture is synthetic,
not the developer's registry credentials.
