# Changelog

This file records notable changes to Devcorator and follows the
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/) format.

## Unreleased

### Changed

- Commands that use the Dev Container CLI warn once about a version other than
  the tested `0.92.0`, then continue automatically after three seconds.
  Other versions are best effort; install `0.92.0` for the supported baseline.

## 0.1.0

Devcorator uses rootless Podman. Commands that invoke the Dev Container CLI
require exactly `@devcontainers/cli` `0.92.0` and reject other versions.

### Added

- Start or reuse a project's Dev Container with `devcorator up` and run commands
  in it with `devcorator exec`. Other native subcommands are forwarded to the
  Dev Container CLI.
- Apply reusable profiles with `--overlay` to add native Features and runtime
  mounts without editing the project's Dev Container definition.
- Run a command in a fresh container with `devcorator run`. It stops the
  container when the command exits; add `--rm` to remove it instead.
- List, stop, or remove workspace containers with `devcorator list`, `stop`,
  and `down` without invoking the Dev Container CLI.
- Manage a local loopback registry for Dev Container Features with
  `devcorator registry`. Stopping the registry preserves its published data.

### Fixed

- Replay recent start events for `up` and `run` with the built-in Podman provider
  so the Dev Container CLI can see container starts that happen while its listener
  opens. Set `podmanStartEventReplay` to `false` in `config.jsonc` to opt out.
- Let the native startup hook read input when `devcorator run` starts from a
  foreground terminal, then return terminal input to the requested command.
- When `run --overlay` finds no project Dev Container definition, report the
  workspace on stderr by default and suggest choosing a project with a definition
  or passing `--config FILE`.

## [0.1.0-rc.1] - 2026-12-14

Devcorator uses rootless Podman. Commands that invoke the Dev Container CLI
require exactly `@devcontainers/cli` `0.92.0` and reject other versions.

### Added

- Start or reuse a project's Dev Container with `devcorator up`, enter it with
  `devcorator exec`, and forward other native subcommands to the Dev Container
  CLI.
- Apply reusable overlay profiles with `--overlay` to add native Features and
  runtime mounts without editing the project's Dev Container definition.
- Run a command in a fresh container with `devcorator run`. Add `--rm` to
  remove that container when the command finishes.
- List, stop, or remove workspace containers with `devcorator list`, `stop`,
  and `down` without invoking the Dev Container CLI.
- Manage a local loopback registry for Dev Container Features with
  `devcorator registry`. Stopping the registry preserves its published data.

[0.1.0-rc.1]: https://github.com/jonathan-tyler/devcorator/releases/tag/v0.1.0-rc.1
