# Changelog

This file records notable changes to Devcorator and follows the
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/) format.

## Unreleased

### Fixed

- Prevent `up` and `run` from stalling when the built-in Podman provider misses
  a start event while opening the listener. Set `podmanStartEventReplay` to
  `false` in `config.jsonc` to opt out.
- Let native startup hooks read input when `devcorator run` starts from a
  foreground terminal, then return the terminal before running the requested command.

## 0.1.0-rc.1 (planned)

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
