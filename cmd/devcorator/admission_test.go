package main_test

import (
	"bufio"
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jonathan-tyler/devcorator/components/overlayprofiles"
	"github.com/jonathan-tyler/devcorator/internal/clitest"
)

func TestNativeAdmissionOutsideSourceCheckout(t *testing.T) {
	binary := filepath.Join(t.TempDir(), "devcorator")

	if output, err := exec.Command("go", "build", "-trimpath", "-o", binary, ".").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, output)
	}

	pin := overlayprofiles.SupportedDevContainerCLI()
	older, newer, _ := clitest.ReleaseNeighbors(t, pin)
	const probe = "#!/bin/sh\nprintf '%s\\n' \"$PROBE_VERSION\"\n"

	for _, scenario := range []struct {
		name, script, observed string
		mode                   os.FileMode
	}{
		{name: "missing"},
		{name: "unreadable", script: probe, mode: 0600},
		{name: "empty", script: "#!/bin/sh\nexit 0\n", mode: 0700},
		{name: "malformed", script: "#!/bin/sh\nprintf 'not-a-version\\n'\n", observed: "not-a-version", mode: 0700},
		{name: "failed probe", script: probe + "exit 37\n", observed: pin, mode: 0700},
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

			for _, operation := range [][]string{{"up", "--workspace-folder", workspace, "--overlay", profile}, {"run", "--", "true"}, {"build"}, {"exec", "printf", "hello"}, {"features", "info", "example.test/features/proof:1"}, {"templates", "apply", "--template-id", "example.test/template:1"}, {"read-configuration"}, {"set-up"}, {"run-user-commands"}, {"outdated"}, {"upgrade"}} {
				command := exec.Command(binary, operation...)
				command.Dir = workspace
				command.Env = []string{"PATH=" + bin, "HOME=" + workspace, "TMPDIR=" + temporary, "DELEGATION_MARKER=" + mutation, "PROBE_VERSION=" + pin}
				output, err := command.CombinedOutput()
				exit, ok := err.(*exec.ExitError)

				if !ok || exit.ExitCode() != 1 {
					t.Fatalf("%q: expected actionable rejection: %v %s", operation, err, output)
				}

				for _, diagnostic := range []string{"observed \"" + scenario.observed + "\"", "@devcontainers/cli@" + pin, "PATH", "devcontainer --version"} {
					if !strings.Contains(string(output), diagnostic) {
						t.Errorf("%q: missing %q in %s", operation, diagnostic, output)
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

	for _, scenario := range []struct {
		name, version, operation string
		wantWarning              bool
	}{
		{"lower", older, "features", true},
		{"tested", pin, "features", false},
		{"higher on up", newer, "up", true},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			checkAdmissionTiming(t, binary, pin, scenario.version, scenario.operation, scenario.wantWarning)
		})
	}

	t.Run("help and standalone registry", func(t *testing.T) {
		checkAdmissionIndependentCommands(t, binary)
	})
}

func checkAdmissionTiming(t *testing.T, binary, pin, version, operation string, wantWarning bool) {
	t.Helper()
	workspace, bin := t.TempDir(), t.TempDir()
	args := []string{"features", "info", "reference with spaces", "--native-opt=a b"}

	if operation == "up" {
		args = []string{"up", "--docker-path", "podman", "--docker-compose-path", "/usr/bin/false",
			"--workspace-folder", workspace, "--id-label", "example=two words"}
	}

	const native = `#!/bin/sh
if [ "$1" = --version ]; then
  printf '%s\n' "$PROBE_VERSION"
  exit 0
fi
printf 'native diagnostic\n' >&2
IFS= read -r data || exit 41
printf '%s\0' "$data" "$@"
exit 37
`
	writeAdmissionTool(t, bin, "devcontainer", native)
	writeAdmissionTool(t, bin, "podman", "#!/bin/sh\nexit 0\n")

	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()

	command := exec.CommandContext(ctx, binary, args...)
	var output bytes.Buffer
	command.Stdout = &output
	command.Stdin = strings.NewReader("input for native only\n")
	command.Dir = workspace
	command.Env = []string{"PATH=" + bin, "HOME=" + workspace, "XDG_CONFIG_HOME=" + workspace, "PROBE_VERSION=" + version}
	diagnostics, err := command.StderrPipe()

	if err != nil {
		t.Fatal(err)
	}

	start := time.Now()

	if err := command.Start(); err != nil {
		t.Fatal(err)
	}

	var warningAt, delegatedAt time.Duration
	var lines []string
	scanner := bufio.NewScanner(diagnostics)

	for scanner.Scan() {
		line := scanner.Text()

		switch {
		case strings.HasPrefix(line, "Warning:"):
			warningAt = time.Since(start)
		case line == "native diagnostic":
			delegatedAt = time.Since(start)
		}

		lines = append(lines, line)
	}

	exit, ok := command.Wait().(*exec.ExitError)
	wantOutput := "input for native only\x00" + strings.Join(args, "\x00") + "\x00"

	if scanner.Err() != nil || !ok || exit.ExitCode() != 37 || output.String() != wantOutput || delegatedAt == 0 {
		t.Fatalf("native delegation changed: exit=%v stdout=%q stderr=%q read=%v", exit, output.String(), lines, scanner.Err())
	}

	t.Logf("version=%s warning=%s delegation=%s exit=%d stdout=%q stderr=%q",
		version, warningAt, delegatedAt, exit.ExitCode(), output.String(), lines)

	if !wantWarning {
		if warningAt != 0 || delegatedAt >= 2500*time.Millisecond || len(lines) != 1 {
			t.Fatalf("tested CLI warned or paused: delegation at %s, stderr %q", delegatedAt, lines)
		}

		return
	}

	wait := delegatedAt - warningAt

	if warningAt == 0 || warningAt >= 2500*time.Millisecond || wait < 2800*time.Millisecond || wait >= 5500*time.Millisecond {
		t.Fatalf("expected early warning and one three-second wait; warning at %s, delegation at %s", warningAt, delegatedAt)
	}

	if len(lines) != 2 || !strings.Contains(lines[0], version) || !strings.Contains(lines[0], pin) || !strings.Contains(lines[0], "will continue") {
		t.Fatalf("expected one warning naming both CLI versions before native diagnostics, got %q", lines)
	}
}

func checkAdmissionIndependentCommands(t *testing.T, binary string) {
	t.Helper()
	workspace, bin := t.TempDir(), t.TempDir()
	probe := filepath.Join(workspace, "cli-probed")
	writeAdmissionTool(t, bin, "devcontainer", "#!/bin/sh\n: > \"$CLI_PROBE\"\nexit 99\n")
	writeAdmissionTool(t, bin, "podman", "#!/bin/sh\nprintf 'fixture engine failure\\n' >&2\nexit 77\n")

	for _, args := range [][]string{{"--help"}, {"up", "--help"}, {"exec", "--help"}, {"run", "--help"}, {"registry", "status"}} {
		command := exec.Command(binary, args...)
		command.Dir = workspace
		command.Env = []string{"PATH=" + bin, "HOME=" + workspace, "XDG_CONFIG_HOME=" + workspace, "CLI_PROBE=" + probe}
		output, err := command.CombinedOutput()
		want := "Usage:"

		if args[0] == "registry" {
			want = "fixture engine failure"
		}

		if (args[0] == "registry") != (err != nil) || !strings.Contains(string(output), want) {
			t.Fatalf("%q: %v: %s", args, err, output)
		}

		if _, err := os.Stat(probe); !os.IsNotExist(err) {
			t.Fatalf("%q probed the CLI: %v", args, err)
		}
	}
}

func writeAdmissionTool(t *testing.T, bin, name, script string) {
	t.Helper()

	if err := os.WriteFile(filepath.Join(bin, name), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
}
