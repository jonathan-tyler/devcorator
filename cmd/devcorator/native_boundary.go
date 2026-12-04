package main

import (
	"regexp"
	"strings"
)

// These are boundary exceptions, not a native option or validity catalogue. Provenance:
// @devcontainers/cli's admitted release, dist/spec-node/devContainersSpecCLI.js builders and
// its bundled yargs-parser consumption rules; see docs/overlay-profile-application.md. Admission and
// the sole version pin remain in overlayprofiles. Offline help necessarily uses these static facts.
// Entries include hidden booleans because they also delimit exec's opaque child. No generic
// --no-* rule applies: the native CLI disables boolean negation. All other long options use
// scalar consumption, including allow-cross-origin-auth-host (array with nargs: 1).
var nativeBoundaryBooleans = map[string]string{
	"help":                           "*",
	"version":                        "*",
	"oci-auth-hardening":             "*",
	"mount-workspace-git-root":       "up exec read-configuration run-user-commands",
	"mount-git-worktree-common-dir":  "up exec read-configuration run-user-commands",
	"remove-existing-container":      "up",
	"build-no-cache":                 "up",
	"expect-existing-container":      "up",
	"skip-post-create":               "up set-up",
	"skip-non-blocking-commands":     "up set-up run-user-commands",
	"prebuild":                       "up run-user-commands",
	"skip-post-attach":               "up run-user-commands",
	"stop-for-personalization":       "run-user-commands",
	"no-cache":                       "build",
	"push":                           "build",
	"no-lockfile":                    "up build",
	"frozen-lockfile":                "up build",
	"include-configuration":          "up set-up",
	"include-merged-configuration":   "up set-up read-configuration",
	"include-features-configuration": "read-configuration",
	"dry-run":                        "upgrade",
	"skip-feature-auto-mapping":      "up build exec read-configuration run-user-commands",
	"skip-persisting-customizations-from-features": "build",
	"omit-config-remote-env-from-metadata":         "up",
	"experimental-lockfile":                        "up build",
	"experimental-frozen-lockfile":                 "up build",
	"omit-syntax-directive":                        "up build",
}

var nativeBoundaryNumber = regexp.MustCompile(`^-(?:[0-9]+(?:\.[0-9]+)?|\.[0-9]+)$`)

// nativeOptionEnd returns the exclusive token boundary without parsing/coercing values,
// accepting/rejecting an option, or changing argv. Unknown options still reach native failure.
func nativeOptionEnd(command string, args []string, index int) int {
	key, _, inline := strings.Cut(args[index], "=")
	end := index + 1

	if inline || end == len(args) || (key != "-h" && !strings.HasPrefix(key, "--")) {
		return end
	}

	commands := nativeBoundaryBooleans[nativeLongOption(key)]
	boolean := key == "-h" || commands == "*" || strings.Contains(" "+commands+" ", " "+command+" ")
	next := args[end]

	if next == "true" || next == "false" || (!boolean && (!strings.HasPrefix(next, "-") || nativeBoundaryNumber.MatchString(next))) {
		return end + 1
	}

	return end
}

// Yargs expands dashed keys to camel-case aliases.
func nativeLongOption(key string) string {
	var canonical strings.Builder

	for _, character := range strings.TrimPrefix(key, "--") {
		if character >= 'A' && character <= 'Z' {
			canonical.WriteRune('-')
			character += 'a' - 'A'
		}

		canonical.WriteRune(character)
	}

	return canonical.String()
}
