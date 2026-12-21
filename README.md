# Devcorator

A CLI for customizing Dev Containers with personal tools, dotfiles, and automation. No repo changes needed.

```mermaid
flowchart LR
    Repo["Repo Dev Container"]

    subgraph Overlay["Personal Overlay"]
        direction TB
        Tools["Tools"]
        Warmup["Warm-up"]
        Dotfiles["Dotfiles"]
    end

    Container["Personalized Dev Container"]

    Repo --> Overlay
    Overlay --> Container
    Repo -. Lifecycle hooks .-> Container
    Overlay -. Lifecycle hooks .-> Container
```

## Usage

Once you [add an overlay](#add-an-overlay), use `devcorator` to run familiar Dev Container commands or try its new subcommands.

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

1. **Reuse a set of Features**\
   Save your Feature selections and options in one overlay profile and use it across compatible projects.
2. **Use local Features without adding them to the repo**\
   The Dev Container CLI resolves local Feature paths relative to the selected configuration file’s directory. The Feature source must be in a subfolder of the workspace-root `.devcontainer/` directory.[^1] Devcorator lets you keep those Features in your overlay without editing the project’s Dev Container configuration.
3. **Configure bind mounts alongside Features**\
   The Feature metadata schema[^2] accepts only `source`, `target`, and `type` in mount entries.[^3] Use a mount string in your overlay for options such as `readonly`.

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

Other subcommands are forwarded to the installed Dev Container CLI; configured runtime defaults may apply.

## Setup

### Install

You’ll need the Dev Container CLI (see [CLI compatibility](docs/cli-compatibility.md)) and rootless Podman, the only supported container runtime.

Download the Linux/amd64 executable archive from [GitHub Releases](https://github.com/jonathan-tyler/devcorator/releases). Replace `VERSION` with the version in the downloaded filename.

```sh
tar -xzf devcorator-VERSION-linux-amd64.tar.gz devcorator
install -Dm755 devcorator "$HOME/.local/bin/devcorator"
```

Put `~/.local/bin` on your `PATH`.

### Add an overlay

Create an overlay directory outside your repo. This layout shows two local Features, one for tools and one for dotfiles. Add other Features for whatever tools or setup tasks you need.

```text
~/.config/devcorator/overlay-profiles/personal/
├── devcontainer.json
└── features/
    ├── tools/
    │   ├── devcontainer-feature.json
    │   └── install.sh # install your tools
    └── dotfiles/
        ├── devcontainer-feature.json
        ├── install.sh # copy configuration files from home/
        └── home/ # configuration files you want to install
```

See the [example overlay](examples/profiles/agent) for a complete profile and the [Dev Container Feature Starter](https://github.com/devcontainers/feature-starter#readme) for help writing installers.

Pass the overlay directory, not the `devcontainer.json` file, to `--overlay`.

## References

Footnotes:

[^1]: [Dev Container Feature distribution: locally referenced Features](https://containers.dev/implementors/features-distribution/#addendum-locally-referenced)
[^2]: [Dev Container Feature metadata schema](https://github.com/devcontainers/spec/blob/main/schemas/devContainerFeature.schema.json)
[^3]: [Dev Containers spec issue #781: mount options in Features](https://github.com/devcontainers/spec/issues/781)
