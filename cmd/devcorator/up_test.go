package main_test

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestUpUsage(t *testing.T) {
	binary := filepath.Join(t.TempDir(), "devcorator")

	if output, err := exec.Command("go", "build", "-o", binary, ".").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, output)
	}

	for _, args := range [][]string{{"up", "--profile"}, {"up", "--profile", ""}, {"up", "--workspace-folder", ""}, {"build", "--docker-path", ""}} {
		output, err := exec.Command(binary, args...).CombinedOutput()
		exit, ok := err.(*exec.ExitError)

		if !ok || exit.ExitCode() != 2 || !strings.Contains(string(output), "requires a") {
			t.Errorf("expected useful usage rejection for %v: %v\n%s", args, err, output)
		}
	}
}
