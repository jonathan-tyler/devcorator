---
name: keep-a-changelog
description: Maintain this repository's Keep a Changelog history when a change has notable user or operator impact, or when preparing a release.
---

# Keep a Changelog

Use the repository's canonical changelog and release process. The default
changelog location is root-level `CHANGELOG.md`; follow established
package-specific locations where releases are independent.

## Format

- Start with `# Changelog` and a brief statement of what it covers. Say whether
  the project follows Semantic Versioning; don't assume that it does.
- Keep `Unreleased` at the top. Use `## [Unreleased]` with a verified comparison
  URL from the latest release to `HEAD`; until then, use `## Unreleased`.
- Below `Unreleased`, list released versions newest first, e.g.,
  `## [1.2.0] - 2025-03-10`. Use actual release dates in `YYYY-MM-DD` form.
- Define the reference links below the entries. For a dated release, compare
  the previous and current releases. For the first release, link to its tag or
  release page if available. Use a plain release heading without brackets when
  no verified URL exists.

Inspect the [annotated changelog](references/example-changelog.md) for a
complete example of the headings, entries, and comparison links.

## Contributing changes

Record notable changes in the same contribution, under `Unreleased`. Write one
bullet per outcome: say what users or operators will notice and what they need
to do. Call out breaking changes and give any needed migration steps. Skip
routine internal changes without a notable effect; don't paste commit logs.

Group entries under the appropriate `###` headings. Omit empty categories:

- `Added`: new functionality.
- `Changed`: changes to existing behavior, including defaults.
- `Deprecated`: functionality still available but slated for removal.
- `Removed`: functionality no longer available.
- `Fixed`: corrections to incorrect behavior.
- `Security`: security fixes or advisories appropriate for publication.

If the repository generates its changelog from fragments, edit the applicable
fragment instead of maintaining a second set of notes.

## Preparing a release

When authorized to prepare release notes, use the project's release version
and date, move only the entries included in that release, and leave an
`Unreleased` section at the top. Update the comparison links using verified
refs. Keep withdrawn releases in the history and mark their headings
`[YANKED]`. Preparing notes does not authorize tagging or publishing.

Before finishing, check that the entry describes the actual change, appears
once in the right section, and doesn't depend on a broken or invented link.
Keep verified release history; report unknown dates, versions, or refs rather
than guessing.

Upstream: [Keep a Changelog 1.1.0](https://keepachangelog.com/en/1.1.0/).
