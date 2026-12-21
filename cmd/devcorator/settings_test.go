package main_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jonathan-tyler/devcorator/components/overlayprofiles"
)

func TestAuthSettingsSelection(t *testing.T) {
	binary := filepath.Join(t.TempDir(), "devcorator")

	if output, err := exec.Command("go", "build", "-o", binary, ".").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, output)
	}

	for _, scenario := range []struct {
		name, settings, want string
		fallback             bool
		unreadable           bool
		unsetXDG             bool
	}{
		{name: "configured JSONC", settings: "{/* name only */\"authSecret\":\"configured\",}", want: `auth secret "configured"`},
		{name: "empty XDG home fallback", settings: `{"authSecret":"fallback"}`, fallback: true, want: `auth secret "fallback"`},
		{name: "unset XDG home fallback", settings: `{"authSecret":"fallback"}`, fallback: true, unsetXDG: true, want: `auth secret "fallback"`},
		{name: "absent file", want: "no-auth-selected"},
		{name: "absent key and extensible reader", settings: `{"future":{"url":"https://example.test/"}}`, want: "no-auth-selected"},
		{name: "malformed", settings: `{"authSecret":`, want: "settings"},
		{name: "comma without value", settings: `{,}`, want: "settings"},
		{name: "unclosed comment", settings: `{/*`, want: "settings"},
		{name: "null object", settings: `null`, want: "settings"},
		{name: "empty configured", settings: `{"authSecret":""}`, want: "authSecret"},
		{name: "null configured", settings: `{"authSecret":null}`, want: "authSecret"},
		{name: "nonstring configured", settings: `{"authSecret":42}`, want: "authSecret"},
		{name: "path configured", settings: `{"authSecret":"/private/auth.json"}`, want: "authSecret"},
		{name: "whitespace configured", settings: `{"authSecret":" "}`, want: "authSecret"},
		{name: "unreadable settings", settings: `{"authSecret":"configured"}`, unreadable: true, want: "read settings"},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			home, xdg, workspace, profile, bin := t.TempDir(), t.TempDir(), t.TempDir(), t.TempDir(), t.TempDir()
			configRoot := xdg

			if scenario.fallback {
				configRoot = filepath.Join(home, ".config")
				xdg = ""
			}

			config := filepath.Join(configRoot, "devcorator", "config.jsonc")

			if scenario.settings != "" {
				if err := os.MkdirAll(filepath.Dir(config), 0700); err != nil {
					t.Fatal(err)
				}

				if err := os.WriteFile(config, []byte(scenario.settings), 0600); err != nil {
					t.Fatal(err)
				}
			}

			if !scenario.fallback {
				homeConfig := filepath.Join(home, ".config", "devcorator", "config.jsonc")

				if err := os.MkdirAll(filepath.Dir(homeConfig), 0700); err != nil {
					t.Fatal(err)
				}

				if err := os.WriteFile(homeConfig, []byte(`{"authSecret":"home-not-selected"}`), 0600); err != nil {
					t.Fatal(err)
				}
			}

			if scenario.unreadable {
				if err := os.Chmod(config, 0000); err != nil {
					t.Fatal(err)
				}
			}

			write := func(path, text string, mode os.FileMode) {
				t.Helper()

				if err := os.WriteFile(path, []byte(text), mode); err != nil {
					t.Fatal(err)
				}
			}

			write(filepath.Join(profile, "devcontainer.json"), `{"features":{}}`, 0600)
			write(filepath.Join(workspace, ".devcontainer.json"), `{"image":"example.test/project:1"}`, 0600)
			write(filepath.Join(bin, "devcontainer"), "#!/bin/sh\nif [ \"$1\" = --version ]; then printf '%s\\n' \"$TEST_CLI_VERSION\"; exit 0; fi\nprintf 'unexpected launch' >&2\nexit 99\n", 0700)
			write(filepath.Join(bin, "podman"), `#!/bin/sh
case "$1" in
  info) printf 'true amd64\n' ;;
  secret) exit 1 ;;
  ps) printf 'no-auth-selected\n' >&2; exit 1 ;;
  *) exit 99 ;;
esac
`, 0700)

			args := []string{"up", "--workspace-folder", workspace, "--config", filepath.Join(workspace, ".devcontainer.json"), "--overlay", profile}
			command := exec.Command(binary, args...)
			command.Env = []string{"HOME=" + home, "PATH=" + bin, "TEST_CLI_VERSION=" + overlayprofiles.SupportedDevContainerCLI()}

			if !scenario.unsetXDG {
				command.Env = append(command.Env, "XDG_CONFIG_HOME="+xdg)
			}

			output, err := command.CombinedOutput()

			if err == nil || !strings.Contains(string(output), scenario.want) || strings.Contains(string(output), "unexpected launch") {
				t.Fatalf("expected %q before launch: %v\n%s", scenario.want, err, output)
			}

			if scenario.settings != "" {
				if err := os.Chmod(config, 0600); err != nil {
					t.Fatal(err)
				}

				data, err := os.ReadFile(config)

				if err != nil || string(data) != scenario.settings {
					t.Fatal("settings changed")
				}
			}

			for _, args := range [][]string{{"--help"}, {"up", "--help"}} {
				command := exec.Command(binary, args...)
				command.Env = []string{"HOME=" + home, "XDG_CONFIG_HOME=" + xdg, "PATH=/nonexistent"}

				if output, err := command.CombinedOutput(); err != nil || !strings.Contains(string(output), "Usage") || strings.Contains(string(output), "auth-secret") {
					t.Fatalf("configuration-independent help: %v\n%s", err, output)
				}
			}
		})
	}
}

func TestAuthOverrideIsUnsupported(t *testing.T) {
	binary := filepath.Join(t.TempDir(), "devcorator")

	if output, err := exec.Command("go", "build", "-o", binary, ".").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, output)
	}

	for _, option := range [][]string{{"--auth-secret", "selected"}, {"--auth-secret="}, {"--auth-secret=selected"}} {
		args := append([]string{"up", "--workspace-folder", t.TempDir(), "--overlay", t.TempDir()}, option...)
		command := exec.Command(binary, args...)
		command.Env = []string{"HOME=" + t.TempDir(), "XDG_CONFIG_HOME=" + t.TempDir(), "PATH=/nonexistent"}
		output, err := command.CombinedOutput()
		exit, exited := err.(*exec.ExitError)

		if !exited || exit.ExitCode() != 2 || !strings.Contains(string(output), "flag provided but not defined: -auth-secret") {
			t.Fatalf("expected unsupported option before external facilities: %v\n%s", err, output)
		}
	}
}
