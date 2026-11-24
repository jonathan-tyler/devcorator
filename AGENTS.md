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

Treat profiles as configuration and native Feature extensions of Devcorator's
supported interfaces. Authoring a different profile ordinarily changes that
profile, not Devcorator source, its repository tests or the product executable.
Scope a product correction only when a demonstrated defect requires one; give
that correction a small synthetic regression rather than importing personal data.

For host-profile authoring, use the named profile-authoring Dev Container and its
explicitly selected writable host-configuration bind mount. Keep the actual profile
definition, Feature resources, rendered payload and profile-specific verification
with that host-owned profile, outside this product repository. During initial
setup, select inputs explicitly and seed only missing resources; preserve settings
and conflicts. Subsequent edits stay within the authorized profile task's scope.
Mount profile data without applying it to the authoring or verification environment.
Only a separately selected target receives the profile.

Use small, self-contained synthetic profiles in repository unit and integration
tests to prove generic loading, validation, application, source/project preservation,
failure and lifecycle behavior. A minimal VimRC is a fixture, not a live-profile
file allowlist. Example tool inventories and exact sample bytes establish only
their fixture's contract; do not make them acceptance criteria for every profile.

Keep any profile-specific checks and their invocation, intended target and expected
outcomes with the selected host profile. Run applicable checks in that target's
intended context, using the read-only profile-verification mount when appropriate.
Do not run synthetic example assertions against personal contents or require a
product test change for a different supported configuration. These boundaries do
not call for a new plugin API, test-discovery schema or central test/session runner.

A profile-only task may finish with no product diff, product build or product-code
review: report the authored result, applicable profile-local verification and the
user's outcome review. Apply proportionate checks and review to executable code
changed in the profile itself. An actual product change retains its normal product
tests and review; profile-only scope is not a waiver for such changes.

The authoring environment does not inherit personal dotfiles or host Git
configuration. Do not assume author identity or global excludes are present, mount
host home/configuration to obtain them, or install the authored profile into the
lab as a workaround. Keep product edits, builds and tests inside a compatible
development container through explicit Dev Container CLI or Podman entry.

Preserve authorized mount and engine boundaries. A read-only profile/socket bind
does not make engine authority read-only. Use synthetic data for product automation.
Keep private payloads out of product fixtures, logs and public artifacts; never
package real credentials in build or published inputs. Live profile setup and
testing require their own authorization; authoring instructions alone do not grant
private access or consent to begin.
