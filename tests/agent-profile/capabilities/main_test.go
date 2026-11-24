package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRequiredCheckCannotBeSkipped(t *testing.T) {
	for _, arguments := range [][]string{{"-check", "skip"}, {"-check", ""}, {"-skip", "zsh"}, {"unexpected"}} {
		var output bytes.Buffer

		if code := run(arguments, &output, &output); code == 0 {
			t.Fatalf("accepted skipped/unknown required check %q: %s", arguments, output.String())
		}
	}
}

func TestMissingTargetToolsFailActionably(t *testing.T) {
	t.Setenv("HOME", "/home/nonroot")
	t.Setenv("PATH", t.TempDir())

	for _, name := range []string{"zsh", "opencode", "imagemagick", "tesseract", "git", "delta", "vim"} {
		t.Run(name, func(t *testing.T) {
			var output bytes.Buffer
			code := run([]string{"-check", name}, &output, &output)

			if code == 0 || !strings.Contains(output.String(), "FAIL "+name+":") || !strings.Contains(output.String(), "executable file not found") {
				t.Fatalf("missing required target tool: code=%d output=%s", code, output.String())
			}
		})
	}
}

func TestOpenCodeVersionAndExecutionFailures(t *testing.T) {
	t.Setenv("HOME", "/home/nonroot")
	directory := t.TempDir()
	t.Setenv("PATH", directory)

	for _, scenario := range []struct {
		body string
		pass bool
	}{
		{"printf '1.999.0\\n'", true},
		{"printf '2.0.0\\n'", false},
		{"printf '1.2.3-beta.1\\n'", false},
		{"printf 'not a version\\n'", false},
		{"exit 17", false},
	} {
		if err := os.WriteFile(filepath.Join(directory, "opencode"), []byte("#!/bin/sh\n"+scenario.body+"\n"), 0700); err != nil {
			t.Fatal(err)
		}

		var output bytes.Buffer
		code := run([]string{"-check", "opencode"}, &output, &output)

		if (code == 0) != scenario.pass {
			t.Fatalf("%s: code=%d output=%s", scenario.body, code, output.String())
		}
	}
}

func TestWorkerHomeIsNotATarget(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	var output bytes.Buffer
	code := run([]string{"-check", "all"}, &output, &output)

	if code == 0 || !strings.Contains(output.String(), "intended nonroot target user") {
		t.Fatalf("worker identity accepted: code=%d output=%s", code, output.String())
	}
}
