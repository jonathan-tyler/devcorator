package main_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestSettingsSyntaxContract(t *testing.T) {
	binary := filepath.Join(t.TempDir(), "devcorator")

	if output, err := exec.Command("go", "build", "-o", binary, ".").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, output)
	}

	for _, scenario := range []struct{ name, input, diagnostic string }{
		{"object", `{}`, "Dev Container CLI admission:"},
		{"comments and trailing commas", "// heading\n{\"future\": [1, /* block */],}", "Dev Container CLI admission:"},
		{"quoted syntax and escapes", `{"future":"/* // ,} \\\"", "authSecret":"named"}`, "Dev Container CLI admission:"},
		{"empty object comma", `{,}`, "expected a value before comma"},
		{"empty array comma", `{"future":[,]}`, "expected a value before comma"},
		{"missing member value", `{"future":,}`, "expected a value before comma"},
		{"consecutive commas", `{"future":1,,}`, "expected a value before comma"},
		{"leading comma", `, {}`, "expected a value before comma"},
		{"missing separator", `{"future":1 "other":2}`, "expected a JSONC object"},
		{"unclosed comment", `{/* sensitive-payload`, "unclosed JSONC comment"},
		{"comment error precedence", `{,} /*`, "unclosed JSONC comment"},
		{"invalid escape", `{"future":"\q-sensitive-payload"}`, "expected a JSONC object"},
		{"unclosed string", `{"future":"sensitive-payload`, "expected a JSONC object"},
		{"sensitive syntax byte", `{"future":sensitive-payload}`, "expected a JSONC object"},
		{"scalar", `"sensitive-payload"`, "expected a JSONC object"},
		{"array", `[]`, "expected a JSONC object"},
		{"null", `null`, "expected a JSONC object"},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			root, workspace, profile := t.TempDir(), t.TempDir(), t.TempDir()
			settings := filepath.Join(root, "devcorator", "config.jsonc")

			if err := os.MkdirAll(filepath.Dir(settings), 0700); err != nil {
				t.Fatal(err)
			}

			for path, data := range map[string]string{
				settings: scenario.input,
				filepath.Join(profile, "devcontainer.json"): `{"features":{}}`,
			} {
				if err := os.WriteFile(path, []byte(data), 0600); err != nil {
					t.Fatal(err)
				}
			}

			command := exec.Command(binary, "up", "--workspace-folder", workspace, "--profile", profile)
			command.Env = []string{"HOME=" + t.TempDir(), "XDG_CONFIG_HOME=" + root, "PATH=/nonexistent"}
			output, err := command.CombinedOutput()
			exit, ok := err.(*exec.ExitError)

			if !ok || exit.ExitCode() != 1 || !strings.Contains(string(output), scenario.diagnostic) {
				t.Fatalf("want exit 1 and %q: %v\n%s", scenario.diagnostic, err, output)
			}

			if scenario.diagnostic != "Dev Container CLI admission:" && !strings.Contains(string(output), "parse settings "+settings+": ") {
				t.Fatalf("missing settings context: %s", output)
			}

			if strings.Contains(string(output), "sensitive-payload") {
				t.Fatalf("supplied value leaked: %s", output)
			}

			data, err := os.ReadFile(settings)

			if err != nil || string(data) != scenario.input {
				t.Fatalf("settings source changed: %v", err)
			}
		})
	}
}
