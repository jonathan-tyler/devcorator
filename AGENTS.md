Reuse existing validation at its owning boundary rather than adding a second
implementation. When Devcorator delegates behavior to the Dev Container CLI,
Podman or another dependency, let that owner validate native inputs instead of
recreating its grammar, option lists, defaults, existence checks or runtime
constraints in Devcorator.

Add local validation only for a Devcorator-specific contract, transformation or
safety requirement that the existing owner cannot enforce. State the requirement
and why delegation is insufficient, and keep the check limited to that need.
For example, enforce overlay structure, conflicts and protected mount destinations
without imposing a competing interpretation of native mount validity.

When local parsing or rewriting is necessary, touch only what Devcorator needs
for its own behavior and safeguards. Preserve other native semantics, values and
unknown fields wherever the application contract permits.
