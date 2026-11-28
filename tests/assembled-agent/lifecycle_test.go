package assembledagent_test

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestObservedNativeLifecycle(t *testing.T) {
	directory := os.Getenv("OVERLAY_PROFILE_PROOF_DIR")

	if directory == "" {
		t.Skip("live observations are produced by the assembled-agent development-lab runner")
	}

	assertNativeLifecycle(t, directory)
}

func assertNativeLifecycle(t *testing.T, directory string) {
	t.Helper()
	workspace := filepath.Join(directory, "target-project")
	read := func(name string) []string {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(directory, name))

		if err != nil {
			t.Fatal(err)
		}

		return strings.Split(strings.TrimSpace(string(data)), "\n")
	}

	fresh := read("fresh.events")
	restart := read("restart.events")
	attach := read("attach.events")
	counts := func(events []string) map[string]int {
		t.Helper()
		result := map[string]int{}

		for _, event := range events {
			fields := strings.Split(event, "|")

			if len(fields) != 5 || fields[4] != workspace {
				t.Fatalf("unexpected event/workspace identity: %q", event)
			}

			uid, err := strconv.Atoi(fields[2])

			if err != nil || uid == 0 {
				t.Fatalf("nonroot execution identity missing: %q", event)
			}

			if fields[0] == "initialize" {
				if fields[1] != "development-lab-cli" {
					t.Fatalf("assembled initialize not in development-lab CLI context: %q", event)
				}
			} else if fields[1] != "target-sibling" || uid != 1000 || fields[3] != "/home/nonroot" {
				t.Fatalf("wrong target-sibling identity: %q", event)
			}

			result[fields[0]]++
		}

		return result
	}

	freshCounts, restartCounts, attachCounts := counts(fresh), counts(restart), counts(attach)

	for _, phase := range []string{"initialize", "on-create", "update-content", "post-create-first", "post-create-second", "post-start", "post-attach"} {
		if freshCounts[phase] != 1 {
			t.Errorf("fresh readiness: %s count=%d", phase, freshCounts[phase])
		}
	}

	// Object entries may race each other, but each belongs between update-content and start.
	if len(fresh) != 7 || !strings.HasPrefix(fresh[0], "initialize|") || !strings.HasPrefix(fresh[1], "on-create|") ||
		!strings.HasPrefix(fresh[2], "update-content|") || !strings.HasPrefix(fresh[3], "post-create-") ||
		!strings.HasPrefix(fresh[4], "post-create-") || !strings.HasPrefix(fresh[5], "post-start|") || !strings.HasPrefix(fresh[6], "post-attach|") {
		t.Fatalf("fresh causal phase order: %v", fresh)
	}

	for _, phase := range []string{"on-create", "update-content", "post-create-first", "post-create-second"} {
		if restartCounts[phase] != 1 || attachCounts[phase] != 1 {
			t.Errorf("create-only phase recurred: %s restart=%d attach=%d", phase, restartCounts[phase], attachCounts[phase])
		}
	}

	if restartCounts["post-start"] != 2 || restartCounts["post-attach"] != 2 ||
		attachCounts["post-start"] != 2 || attachCounts["post-attach"] != 3 {
		t.Fatalf("restart/explicit attach recurrence: restart=%v attach=%v", restartCounts, attachCounts)
	}
}
