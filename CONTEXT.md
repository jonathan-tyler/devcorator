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
