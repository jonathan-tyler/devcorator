package main_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestUpValidatesProfileBeforeFacilities(t *testing.T) {
	binary := filepath.Join(t.TempDir(), "devcorator")

	if output, err := exec.Command("go", "build", "-o", binary, ".").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, output)
	}

	workspace := t.TempDir()
	profile := t.TempDir()

	if err := os.WriteFile(filepath.Join(profile, "devcontainer.json"), []byte(`{
		// Profiles cannot replace the project's image.
		"features": {}, "image": "unexpected",
	}`), 0600); err != nil {
		t.Fatal(err)
	}

	command := exec.Command(binary, "up", "--workspace-folder", workspace, "--profile", profile)
	command.Env = []string{"PATH=/nonexistent", "HOME=" + t.TempDir()}
	output, err := command.CombinedOutput()

	if err == nil || !strings.Contains(string(output), "unsupported profile field") {
		t.Fatalf("expected profile rejection before facility lookup: %v\n%s", err, output)
	}
}

func TestProfileInputsAndMissingFacilities(t *testing.T) {
	binary := filepath.Join(t.TempDir(), "devcorator")

	if output, err := exec.Command("go", "build", "-o", binary, ".").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, output)
	}

	for _, scenario := range []struct {
		name    string
		profile string
		meaning string
	}{
		{"malformed", `{"features":`, "parse"},
		{"no features", `{"name":"profile"}`, "requires native features"},
		{"null features", `{"features":null}`, "features must be an object"},
		{"wrong options", `{"features":{"./proof":42}}`, "native boolean, string or object"},
		{"native JSONC", "{/* comment */\"features\":{\"ghcr.io/example/features/proof:1\":{\"enabled\":true,},},}", "install devcontainer"},
		{"string escapes", `{"name":"/*not a comment*/ https://example.test/\\\"", "features":{}}`, "install devcontainer"},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			workspace, profile := t.TempDir(), t.TempDir()

			if err := os.WriteFile(filepath.Join(profile, "devcontainer.json"), []byte(scenario.profile), 0600); err != nil {
				t.Fatal(err)
			}

			command := exec.Command(binary, "up", "--workspace-folder", workspace, "--profile", profile)
			command.Env = []string{"PATH=/nonexistent", "HOME=" + t.TempDir()}
			output, err := command.CombinedOutput()

			if err == nil || !strings.Contains(string(output), scenario.meaning) {
				t.Fatalf("expected %s: %v\n%s", scenario.meaning, err, output)
			}
		})
	}

	for _, args := range [][]string{{"up"}, {"up", "--profile", "x"}, {"up", "--workspace-folder", "x"}, {"up", "--unknown"}} {
		output, err := exec.Command(binary, args...).CombinedOutput()
		exit, ok := err.(*exec.ExitError)

		if !ok || exit.ExitCode() != 2 || !strings.Contains(string(output), "requires --workspace-folder") {
			t.Errorf("expected useful usage rejection for %v: %v\n%s", args, err, output)
		}
	}
}

func TestUnreadableProfileIsRejectedBeforeFacilities(t *testing.T) {
	binary := filepath.Join(t.TempDir(), "devcorator")

	if output, err := exec.Command("go", "build", "-o", binary, ".").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, output)
	}

	profile, workspace := t.TempDir(), t.TempDir()
	path := filepath.Join(profile, "devcontainer.json")

	if err := os.WriteFile(path, []byte(`{"features":{}}`), 0000); err != nil {
		t.Fatal(err)
	}

	command := exec.Command(binary, "up", "--workspace-folder", workspace, "--profile", profile)
	command.Env = []string{"PATH=/nonexistent", "HOME=" + t.TempDir()}
	output, err := command.CombinedOutput()

	if err == nil || !strings.Contains(string(output), "read "+path) || !strings.Contains(string(output), "permission denied") {
		t.Fatalf("expected actionable unreadable input rejection: %v\n%s", err, output)
	}
}
