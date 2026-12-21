// Package clitest builds synthetic Dev Container CLI inputs for repository tests.
package clitest

import (
	"fmt"
	"strings"
	"testing"
)

// ReleaseNeighbors supplies stable candidates with known precedence around a fixture pin.
func ReleaseNeighbors(t testing.TB, pin string) (older, newer, nextMajor string) {
	t.Helper()

	release, _, _ := strings.Cut(pin, "+")
	var major, minor, patch int

	if _, err := fmt.Sscanf(release, "%d.%d.%d", &major, &minor, &patch); err != nil {
		t.Fatalf("expected a stable CLI fixture pin, got %q: %v", pin, err)
	}

	if release != fmt.Sprintf("%d.%d.%d", major, minor, patch) || major < 0 || minor < 0 || patch < 0 {
		t.Fatalf("expected a stable CLI fixture pin, got %q", pin)
	}

	switch {
	case patch > 0:
		older = fmt.Sprintf("%d.%d.%d", major, minor, patch-1)
	case minor > 0:
		older = fmt.Sprintf("%d.%d.0", major, minor-1)
	case major > 0:
		older = fmt.Sprintf("%d.0.0", major-1)
	default:
		t.Fatalf("no older stable release exists for %q", pin)
	}

	return older, fmt.Sprintf("%d.%d.0", major, minor+1), fmt.Sprintf("%d.0.0", major+1)
}
