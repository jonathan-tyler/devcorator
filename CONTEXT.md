# Devcorator

Devcorator owns a trusted Go development environment with access to the developer's
local rootless container engine. Product command behavior and reusable environment
extensions are separate from this environment's responsibilities.

## Language

**Outer environment**:
The developer's toolchain environment, entrusted with the developer's container-engine
authority. It is not an isolation boundary for untrusted work.
_Avoid_: Agent sandbox

**Sibling environment**:
A separate environment managed through the same host engine as the outer environment,
not an engine nested inside it.
_Avoid_: Nested container engine

**Workspace identity**:
The same checkout as seen by the developer, outer environment, and host engine;
its identity must remain consistent when creating siblings.
_Avoid_: Interchangeable workspace alias

**Project workspace folder**:
The host project directory associated with a selected definition and supplied as
the workspace folder. It is distinct from the caller's current directory, the
configuration directory and the in-container workspace.

**Dev Container definition**:
A configuration and the adjacent resources needed to materialize it. It is distinct
from the effective configuration and the resulting container.

**Overlay profile**:
A selectable customization containing native Features, optional native runtime mounts
and an optional display name. A separate ordinary Dev Container definition supplies
the environment.
