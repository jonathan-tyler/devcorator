//go:build target

package main

import (
	"bytes"
	"os"
	"strings"
	"testing"
)

// This suite is compiled in the development environment and run only in a disposable target.
func TestTargetRenderedConfigurationRejectsChangedBytesAndModes(t *testing.T) {
	path := "/home/nonroot/.vimrc"
	original, err := os.ReadFile(path)

	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		if err := os.WriteFile(path, original, 0644); err != nil {
			t.Error(err)
		}

		if err := os.Chmod(path, 0644); err != nil {
			t.Error(err)
		}
	})

	assertResult := func(pass bool) {
		t.Helper()
		var output bytes.Buffer
		code := run([]string{"-check", "configuration"}, &output, &output)

		if (code == 0) != pass || (!pass && !strings.Contains(output.String(), "FAIL configuration:")) {
			t.Fatalf("configuration check: code=%d output=%s", code, output.String())
		}
	}

	assertResult(true)

	if err := os.WriteFile(path, []byte("incorrect rendered bytes\n"), 0644); err != nil {
		t.Fatal(err)
	}

	assertResult(false)

	if err := os.WriteFile(path, original, 0644); err != nil {
		t.Fatal(err)
	}

	if err := os.Chmod(path, 0600); err != nil {
		t.Fatal(err)
	}

	assertResult(false)

	if err := os.Chmod(path, 0644); err != nil {
		t.Fatal(err)
	}

	assertResult(true)
}
