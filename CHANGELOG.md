# Changelog

This file records notable changes to Devcorator and follows the
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/) format.

## [Unreleased]

## [0.1.0] - 2026-12-20

Devcorator uses rootless Podman. The tested and supported version of
`@devcontainers/cli` is `0.93.0`.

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

### Changed

- Commands that invoke another usable Dev Container CLI version warn once on
  stderr, wait three seconds, then proceed automatically without prompting.
  Other versions are best effort and are not officially supported.
- Inspect workspace-labelled containers in batches for `list` and workspace-based
  `down`, reducing Podman calls without changing which containers match.

### Fixed

- Replay recent start events for `up` and `run` with the built-in Podman provider
  so the Dev Container CLI can see container starts that happen while its listener
  opens. Set `podmanStartEventReplay` to `false` in `config.jsonc` to opt out.
- Let the native startup hook read input when `devcorator run` starts from a
  foreground terminal, then return terminal input to the requested command.
- When `run --overlay` is attached to a foreground terminal and the native
  startup process stops, report the last confirmed startup phase on stderr and
  show how to cancel from another terminal. A slow startup alone does not trigger
  this diagnostic.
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
[Unreleased]: https://github.com/jonathan-tyler/devcorator/compare/v0.1.0...HEAD
[0.1.0]: https://github.com/jonathan-tyler/devcorator/releases/tag/v0.1.0
