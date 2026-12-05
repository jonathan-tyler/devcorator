# Devcorator

Devcorator adds personal tools, dotfiles, and behavior to Dev Containers without editing config files.

```mermaid
flowchart LR
    Repo["Your Dev Container layers"]

    subgraph Overlay["Custom overlay"]
        Tools["Tools layer"] --> Warmup["Warm-up layer"] --> Dotfiles["Dotfiles layer"]
    end

    Up["<code>devcorator up --overlay DIR</code>"]

    Repo --> Tools
    Dotfiles --> Up
    Repo -. Repo lifecycle events .-> Up
    Overlay -. Overlay lifecycle events .-> Up
```

*Illustrative layer order. A dedicated warm-up layer is a future idea.*

## Usage

Devcorator extends the Dev Container CLI's interface. After configuring an overlay with tools and dotfiles, run familiar subcommands or try new ones.

```sh
devcorator up --overlay /path/to/overlay
devcorator exec nvim
devcorator down

# Alternatively:
devcorator run --rm --overlay /path/to/overlay -- nvim
```

## Why not just use `--additional-features`?

If you only need to add Features, use the Dev Container CLI with `--additional-features`. A composition Feature can bundle tools and dotfiles, too.

Use Devcorator to:

1. **Reuse a set of Features.** Save your Feature selections and options in one overlay profile and use it across compatible projects.
2. **Use local Features without adding them to the repo.** The native CLI resolves local Feature paths relative to `devcontainer.json` and requires them to stay under the workspace’s `.devcontainer/` directory.[^1] Devcorator lets you keep those Feature files with your overlay instead.
3. **Add read-only bind mounts alongside Features.** The Feature metadata schema has no way to declare a mount as read-only.[^2] Devcorator lets you declare it in the overlay profile.

## New subcommands

- `stop` — stop a selected container.
- `down` — stop and remove a selected container without removing its volumes.
- `list` — list workspace containers.
- `registry` — manage the local registry.
- `run` — run one command in a fresh container. Put the command and its arguments after `--`.

## New behavior

### `up` | `build` | `read-configuration`

- `--overlay DIR` — apply a personal overlay without editing the source configuration.
- `--pick` — interactively resolve project-configuration and profile choices.

### `up`

- Warns when container reuse means selected customizations might not have been applied.

### `exec` | `stop` | `down`

- `--pick` — interactively choose between matching containers.
- Workspace, configuration and container-ID selectors must agree.
- Revalidates the selected container before acting.

### `exec`

- Executes against the selected running container.
- Preserves child arguments, streams, exit status and terminal behavior.

### `run`

- Accepts `--overlay DIR` and `--pick` for the fresh container.
- Stops its own container when the command exits, even if the command fails. Use `--rm` to remove it instead of keeping it stopped.

For a project that provides `make test`, run it in a fresh container and remove that container afterward:

```sh
devcorator run --rm --workspace-folder "$PWD" -- make test
```

Removing the container does not remove its volumes or undo writes to a mounted workspace.

---

Other subcommands are forwarded to the installed Dev Container CLI; configured runtime defaults may apply. Interactive picking is opt-in and requires a terminal.

## Install

Download the Linux/amd64 executable archive from [GitHub Releases](https://github.com/jonathan-tyler/devcorator/releases). Replace `VERSION` with the version in the downloaded filename.

```sh
tar -xzf devcorator-VERSION-linux-amd64.tar.gz devcorator
install -Dm755 devcorator "$HOME/.local/bin/devcorator"
```

Put `~/.local/bin` on your `PATH`, set up rootless Podman, and install the [pinned Dev Container CLI version](components/overlayprofiles/internal/core/devcontainer-cli-version.txt).

[^1]: [CLI source](https://github.com/devcontainers/cli/blob/v0.91.0/src/spec-configuration/containerFeaturesConfiguration.ts#L835-L861)
[^2]: [Feature schema](https://github.com/devcontainers/spec/blob/main/schemas/devContainerFeature.schema.json) · [Issue #781](https://github.com/devcontainers/spec/issues/781)

