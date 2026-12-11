package environment_test

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jonathan-tyler/devcorator/components/overlayprofiles"
)

func command(t *testing.T, name string, args ...string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()

	cmd := exec.CommandContext(ctx, name, args...)
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()

	// Keep CLI build diagnostics beside the disposable workspace, including on failure.
	if name == "devcontainer" && len(args) > 2 && args[0] == "up" {
		if writeErr := os.WriteFile(filepath.Join(args[2], "up.log"), []byte(stderr.String()), 0644); writeErr != nil {
			t.Errorf("save sibling build diagnostics: %v", writeErr)
		}
	}

	if err != nil {
		t.Fatalf("%s %q: %v\n%s\n%s", name, args, err, out, stderr.String())
	}

	if len(out) < 2000 {
		t.Logf("%s %q: %s", name, args, strings.TrimSpace(string(out)))
	} else {
		t.Logf("%s %q: %d bytes of structured output", name, args, len(out))
	}

	return strings.TrimSpace(string(out))
}

func TestMain(m *testing.M) {
	if _, err := os.Stat("/run/.containerenv"); err != nil || os.Getuid() == 0 || os.Getenv("HOME") != "/home/nonroot" {
		println("Run inside the nonroot development container through devcontainer exec")
		os.Exit(1)
	}

	os.Exit(m.Run())
}

func TestToolchainCompilesAndRuns(t *testing.T) {
	homeFile, err := os.CreateTemp(os.Getenv("HOME"), "writable-home-*")

	if err != nil {
		t.Fatal(err)
	}

	homeFile.Close()
	t.Cleanup(func() { os.Remove(homeFile.Name()) })

	for _, tool := range []struct{ name, arg string }{
		{"go", "version"}, {"gopls", "version"}, {"node", "--version"},
		{"npm", "--version"}, {"devcontainer", "--version"}, {"git", "--version"},
		{"dev-podman", "version"},
	} {
		command(t, tool.name, tool.arg)
	}

	fixture := filepath.Join(t.TempDir(), "hello")
	command(t, "go", "build", "-o", fixture, "fixtures/go/main.go")

	if got := command(t, fixture); got != "go-toolchain-ok" {
		t.Fatalf("compiled fixture returned %q", got)
	}
}

func TestInstalledCLIMatchesAdmission(t *testing.T) {
	if installed := command(t, "devcontainer", "--version"); installed != overlayprofiles.SupportedDevContainerCLI() {
		t.Fatalf("installed CLI %q differs from admitted %q", installed, overlayprofiles.SupportedDevContainerCLI())
	}
}

func TestInstalledCLIReadsConfiguration(t *testing.T) {
	workspace := t.TempDir()
	config := filepath.Join(workspace, ".devcontainer.json")
	source := []byte(`{"name":"configuration probe","image":"example.invalid/probe:1","remoteUser":"nonroot"}`)

	if err := os.WriteFile(config, source, 0600); err != nil {
		t.Fatal(err)
	}

	output := command(t, "devcontainer", "read-configuration", "--workspace-folder", workspace,
		"--config", config, "--docker-path", "dev-podman", "--mount-workspace-git-root=false")

	var result struct {
		Configuration struct {
			Name, Image, RemoteUser string
		}
	}

	if err := json.Unmarshal([]byte(output), &result); err != nil {
		t.Fatalf("decode native configuration: %v", err)
	}

	if got := result.Configuration; got.Name != "configuration probe" || got.Image != "example.invalid/probe:1" || got.RemoteUser != "nonroot" {
		t.Fatalf("unexpected native configuration: %+v", got)
	}
}

func TestGoCacheSettingsAndFallbackRejection(t *testing.T) {
	for setting, expected := range map[string]string{
		"GOMODCACHE": "/home/nonroot/go/pkg/mod",
		"GOCACHE":    "/home/nonroot/.cache/go-build",
	} {
		if actual := command(t, "go", "env", setting); actual != expected {
			t.Fatalf("%s = %q, want %q", setting, actual, expected)
		}

		cmd := exec.Command("dev-environment-check")
		cmd.Env = append(os.Environ(), setting+"="+t.TempDir())
		out, err := cmd.CombinedOutput()

		if err == nil || !strings.Contains(string(out), "Go cache unavailable: "+setting) {
			t.Fatalf("private fallback accepted: err=%v output=%s", err, out)
		}
	}
}

func TestMissingSocketIsActionable(t *testing.T) {
	cmd := exec.Command("dev-environment-check")
	cmd.Env = append(os.Environ(), "CONTAINER_HOST=unix:///run/podman/absent.sock")
	out, err := cmd.CombinedOutput()

	if err == nil || !strings.Contains(string(out), "Podman socket unavailable:") || !strings.Contains(string(out), "do not broaden permissions") {
		t.Fatalf("missing socket: err=%v output=%s", err, out)
	}

	t.Logf("Missing socket rejected: %s", out)
}
