package main_test

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestHelpProcess(t *testing.T) {
	binary := filepath.Join(t.TempDir(), "devcorator")
	build := exec.Command("go", "build", "-o", binary, ".")

	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, output)
	}

	for _, args := range [][]string{nil, {"-h"}, {"--help"}} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			command := exec.Command(binary, args...)
			// No external programs or usable engine endpoint are available to help.
			command.Env = []string{"PATH=/nonexistent", "HOME=" + t.TempDir(), "CONTAINER_HOST=unix:///nonexistent"}
			output, err := command.CombinedOutput()

			if err != nil {
				t.Fatalf("help: %v\n%s", err, output)
			}

			for _, meaning := range []string{"Devcorator", "Usage:", "--help", "only"} {
				if !strings.Contains(string(output), meaning) {
					t.Errorf("help missing %q: %s", meaning, output)
				}
			}
		})
	}
}

func TestUnsupportedArguments(t *testing.T) {
	binary := filepath.Join(t.TempDir(), "devcorator")
	build := exec.Command("go", "build", "-o", binary, ".")

	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, output)
	}

	for _, args := range [][]string{{"decorate"}, {"--unknown"}, {"--help", "extra"}, {"-h", "--help"}} {
		command := exec.Command(binary, args...)
		output, err := command.CombinedOutput()
		exit, ok := err.(*exec.ExitError)

		if !ok || exit.ExitCode() != 2 || !strings.Contains(string(output), "unsupported arguments") {
			t.Errorf("%v: expected usage error, got %v: %s", args, err, output)
		}
	}
}
