package main_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestNativeAdmissionOutsideSourceCheckout(t *testing.T) {
	binary := filepath.Join(t.TempDir(), "devcorator")

	if output, err := exec.Command("go", "build", "-trimpath", "-o", binary, ".").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, output)
	}

	for _, scenario := range []struct {
		name, script, observed string
		mode                   os.FileMode
	}{
		{name: "missing"},
		{name: "unreadable", script: "#!/bin/sh\nprintf '0.92.0\\n'\n", mode: 0600},
		{name: "empty", script: "#!/bin/sh\nexit 0\n", mode: 0700},
		{name: "malformed", script: "#!/bin/sh\nprintf 'not-a-version\\n'\n", observed: "not-a-version", mode: 0700},
		{name: "previous stable", script: "#!/bin/sh\nprintf '0.91.0\\n'\n", observed: "0.91.0", mode: 0700},
		{name: "prerelease", script: "#!/bin/sh\nprintf '0.92.0-rc.1\\n'\n", observed: "0.92.0-rc.1", mode: 0700},
		{name: "failed probe", script: "#!/bin/sh\nprintf '0.92.0\\n'\nexit 1\n", observed: "0.92.0", mode: 0700},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			workspace, profile, bin, temporary := t.TempDir(), t.TempDir(), t.TempDir(), t.TempDir()
			mutation := filepath.Join(bin, "delegated-work")

			if err := os.WriteFile(filepath.Join(profile, "devcontainer.json"), []byte(`{"features":{}}`), 0600); err != nil {
				t.Fatal(err)
			}

			if scenario.script != "" {
				script := strings.Replace(scenario.script, "#!/bin/sh\n", "#!/bin/sh\nif [ \"$1\" != --version ]; then : > \"$DELEGATION_MARKER\"; exit 99; fi\n", 1)

				if err := os.WriteFile(filepath.Join(bin, "devcontainer"), []byte(script), scenario.mode); err != nil {
					t.Fatal(err)
				}
			}

			if err := os.WriteFile(filepath.Join(bin, "podman"), []byte("#!/bin/sh\n: > '"+mutation+"'\nexit 99\n"), 0700); err != nil {
				t.Fatal(err)
			}

			for _, operation := range [][]string{{"up", "--workspace-folder", workspace, "--overlay", profile}, {"build"}, {"exec", "printf", "hello"}, {"features", "info", "example.test/features/proof:1"}, {"templates", "apply", "--template-id", "example.test/template:1"}, {"read-configuration"}, {"set-up"}, {"run-user-commands"}, {"outdated"}, {"upgrade"}} {
				command := exec.Command(binary, operation...)
				command.Dir = workspace
				command.Env = []string{"PATH=" + bin, "HOME=" + workspace, "TMPDIR=" + temporary, "DELEGATION_MARKER=" + mutation}
				output, err := command.CombinedOutput()
				exit, ok := err.(*exec.ExitError)

				if !ok || exit.ExitCode() != 1 {
					t.Fatalf("expected actionable rejection: %v %s", err, output)
				}

				for _, diagnostic := range []string{"required @devcontainers/cli 0.92.0", "observed \"" + scenario.observed + "\"", "@devcontainers/cli@0.92.0", "PATH", "devcontainer --version"} {
					if !strings.Contains(string(output), diagnostic) {
						t.Errorf("missing %q in %s", diagnostic, output)
					}
				}

				if _, err := os.Stat(mutation); !os.IsNotExist(err) {
					t.Fatalf("admission delegated work: %v", err)
				}

				entries, err := os.ReadDir(temporary)

				if err != nil || len(entries) != 0 {
					t.Fatalf("admission created effective state: %v %v", entries, err)
				}
			}
		})
	}
}
