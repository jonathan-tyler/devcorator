# Annotated Changelog Example

The dated release and comparison links below come from the upstream changelog
at the `v1.1.0` guidance tag. The `Unreleased` bullet is fictional; upstream's
`Unreleased` section was empty. This is a worked example, not history to copy
into another project. See the [third-party notice](../THIRD-PARTY-NOTICES.md).

```markdown
# Changelog

This file records notable changes to Keep a Changelog.

## [Unreleased]

### Fixed

- Preserve the selected version when readers switch languages.

## [1.0.0] - 2017-06-20

### Added

- New visual identity by [@tylerfortune8](https://github.com/tylerfortune8).
- Version navigation.

[Unreleased]: https://github.com/olivierlacan/keep-a-changelog/compare/v1.0.0...HEAD
[1.0.0]: https://github.com/olivierlacan/keep-a-changelog/compare/v0.3.0...v1.0.0
```

- The pending bullet describes a reader-visible effect, not the implementation
  or a commit title. `Fixed` groups it separately from new functionality.
- The dated section uses the release version, not the version of the guidance.
  The previous release is outside this excerpt, but its ref is still the start
  of the `1.0.0` comparison.
- Each bracketed version heading uses the matching link definition. Without a
  verified comparison or release URL, use an unlinked heading rather than
  copying these URLs or adding placeholders.
