# Manual local-profile trials

Use a fresh disposable sibling to observe a trusted local profile without repeating
the lab build, native `up`, target selection and cleanup checklist. The runner
prepares infrastructure; **you decide pass or fail**. This is not an isolation
boundary for untrusted Features.

## Prerequisites

Run from the physical Linux/WSL amd64 host as the nonroot Podman user. Follow the
[development environment prerequisites](development-environment.md#prerequisites-and-usage)
first. The runner additionally needs Bash, jq, Git, flock, timeout, realpath and
SHA-256/core utilities on PATH; `just` is optional. It installs nothing and does
not change host services, permissions or trust. Reserve capacity for the configured
development lab and the bounded target before starting.

The profile directory contains native JSONC `devcontainer.json`: required
`features`, optional `name`, relative local or OCI Feature references. The example
at `examples/profiles/agent/.devcontainer` installs tools and copies `.vimrc` and
`.config/devcorator/agent.conf`. It is not an arbitrary dotfile synchronizer.
See [profile application](profile-application.md) for the product contract.

## Start, observe, finish

From this checkout on the host:

```bash
just devcontainer try-profile examples/profiles/agent/.devcontainer
# Observe the target shell; exit it when done.
just devcontainer finish-profile
```

An omitted outcome is recorded as `unrecorded`, never inferred from successful
startup, shell exit or cleanup. To record your explicit observation instead:

```bash
just devcontainer finish-profile pass tools
# Or: just devcontainer finish-profile fail dotfiles
```

Notes are deliberately limited to sanitized categories: `none`, `tools`,
`dotfiles`, `auth`, `startup`, `cleanup`, `other`. Do not put credentials or private
contents in terminal summaries. Free-form notes are not accepted.

Without `just`, the equivalent entries are:

```bash
bash profile-trial/run.sh try-profile examples/profiles/agent/.devcontainer
bash profile-trial/run.sh finish-profile --outcome pass --note tools
```

The direct start also accepts `--auth-secret NAME` and, after `--`, an entry command
instead of the default Bash shell. Native settings remain authoritative:
`$XDG_CONFIG_HOME/devcorator/config.jsonc`, falling back to
`~/.config/devcorator/config.jsonc`, may select optional `authSecret`. An explicit
nonempty name overrides that selection. The runner does not create, render, copy,
refresh or delete authentication material. Native validation, absent-selection
behavior and read-only runtime delivery are unchanged.

## Identity and recovery

There is one active trial per physical checkout. The runner builds the current
native executable with Go inside the configured lab, invokes product `up` on the
host, then enters the exact returned target through Dev Container CLI `exec`.
It preserves the canonical workspace identity, relative Feature sources and
original profile files. The Hummingbird/nonroot target is based on the existing
profile-runtime fixture, with CPU/memory/PID limits and a bounded writable `/tmp`.
The existing host provider replays real start events from each startup's recorded
invocation time, so fast starts are not mistaken for missing readiness. Lab startup
has a 300-second TERM/10-second KILL bound; native target preparation has a
600-second TERM/10-second KILL bound. Interactive target entry is not timed out.

Private ignored `.profile-trial/` holds the active journal, actual source revision
and dirty-file disclosure, binary hash/build provenance, engine socket, exact
target/effective paths, lab identity and initial state. It is mode 0700; files are
private. Do not move the checkout, change engine sockets or edit the journal during
a trial. A changed revision/dirty-state during build is rejected. A dirty build
is disclosed, not presented as an immutable clean-source build.

After a failed start or catchable interruption, owned subjects are reconciled and
the journal remains for `finish-profile`. After a crash that bypasses traps, run
the same finish command in a later process. Concurrent operations, unfinished
sessions, multiple matching labs/targets, changed labels and uncertain ownership
are refused rather than silently replaced. Diagnose the exact saved IDs with
host `podman inspect` before retrying; do not delete the active journal to bypass
a refusal. A still-active operation holds the local flock; wait for it to exit.

Finish removes only the owned disposable target. A lab created or started for the
trial is stopped and retained, verified by exact ID from the host. An already
running borrowed lab remains running; its ownership does not transfer to the trial.
Completed journals move into their session directory as `result.json`.

## Private data and retained state

**Before starting with private inputs**, understand that trusted Feature code runs
with host-engine authority. Inputs may persist in local Feature images, shared
build cache, effective configuration and private logs/session directories. The
runner does not mount the host home, publish/export images, upload caches or
promise secure erasure. It retains images, caches, existing secrets and local
session artifacts, including target workspace/effective state, for diagnosis.
Remove only inspected, no-longer-needed local artifacts after finish; do not use
global prune. Retained data is not a credential storage or synchronization API.

Automated checks use only the committed synthetic profile payload and disposable
dummy secrets. They prove infrastructure/tool/file behavior, not a human verdict
or useful authenticated-provider access. Run `bash tests/profile-trial/public.sh`
for host routing checks; `bash tests/profile-trial/live.sh` exercises the real
host/lab/native/target lifecycle and needs exclusive access to this checkout.
