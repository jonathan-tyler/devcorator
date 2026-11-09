package main_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestAuthSettingsSelection(t *testing.T) {
	binary := filepath.Join(t.TempDir(), "devcorator")

	if output, err := exec.Command("go", "build", "-o", binary, ".").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, output)
	}

	for _, scenario := range []struct {
		name, settings, want string
		fallback             bool
		args                 []string
	}{
		{name: "configured JSONC", settings: "{/* name only */\"authSecret\":\"configured\",}", want: `auth secret "configured"`},
		{name: "home fallback", settings: `{"authSecret":"fallback"}`, fallback: true, want: `auth secret "fallback"`},
		{name: "explicit override", settings: `{"authSecret":"superseded-missing"}`, args: []string{"--auth-secret", "selected"}, want: `auth secret "selected"`},
		{name: "flag without file", args: []string{"--auth-secret", "selected"}, want: `auth secret "selected"`},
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
		{name: "invalid superseded config", settings: `{"authSecret":""}`, args: []string{"--auth-secret", "selected"}, want: "authSecret"},
		{name: "explicit empty", settings: `{"authSecret":"configured"}`, args: []string{"--auth-secret="}, want: "--auth-secret"},
		{name: "explicit bytes", args: []string{"--auth-secret", `{"key":"not-a-name"}`}, want: "--auth-secret"},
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

			write := func(path, text string, mode os.FileMode) {
				t.Helper()

				if err := os.WriteFile(path, []byte(text), mode); err != nil {
					t.Fatal(err)
				}
			}

			write(filepath.Join(profile, "devcontainer.json"), `{"features":{}}`, 0600)
			write(filepath.Join(bin, "devcontainer"), "#!/bin/sh\nprintf 'unexpected launch' >&2\nexit 99\n", 0700)
			write(filepath.Join(bin, "podman"), `#!/bin/sh
case "$1" in
  info) printf 'true amd64\n' ;;
  secret) exit 1 ;;
  ps) printf 'no-auth-selected\n' >&2; exit 1 ;;
  *) exit 99 ;;
esac
`, 0700)

			args := append([]string{"up", "--workspace-folder", workspace, "--profile", profile}, scenario.args...)
			command := exec.Command(binary, args...)
			command.Env = []string{"HOME=" + home, "XDG_CONFIG_HOME=" + xdg, "PATH=" + bin}
			output, err := command.CombinedOutput()

			if err == nil || !strings.Contains(string(output), scenario.want) || strings.Contains(string(output), "unexpected launch") {
				t.Fatalf("expected %q before launch: %v\n%s", scenario.want, err, output)
			}

			if scenario.settings != "" {
				data, err := os.ReadFile(config)

				if err != nil || string(data) != scenario.settings {
					t.Fatal("settings changed")
				}
			}

			for _, args := range [][]string{{"--help"}, {"up", "--help"}} {
				command := exec.Command(binary, args...)
				command.Env = []string{"HOME=" + home, "XDG_CONFIG_HOME=" + xdg, "PATH=/nonexistent"}

				if output, err := command.CombinedOutput(); err != nil || !strings.Contains(string(output), "Usage") {
					t.Fatalf("configuration-independent help: %v\n%s", err, output)
				}
			}
		})
	}
}
