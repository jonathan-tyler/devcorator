package agentprofile_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func seed(t *testing.T, directory string) (string, error) {
	t.Helper()
	command := exec.Command("bash", "../../examples/profiles/agent/setup.sh", directory)
	command.Env = append(os.Environ(), "BASH_ENV=/dev/null")
	output, err := command.CombinedOutput()

	return string(output), err
}

func write(t *testing.T, path, value string) {
	t.Helper()

	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(path, []byte(value), 0644); err != nil {
		t.Fatal(err)
	}
}

func requireBytes(t *testing.T, path, value string) {
	t.Helper()
	data, err := os.ReadFile(path)

	if err != nil || string(data) != value {
		t.Fatalf("%s: got %q, %v; want %q", path, data, err, value)
	}
}

func TestSetupSeedsRelativeResourcesAndPreservesExistingState(t *testing.T) {
	directory := t.TempDir()
	settings := "{ // Preserve unknown settings and an external profiles directory.\n\"profilesDirectory\":\"/other/profiles\",\n}\n"
	write(t, filepath.Join(directory, "config.jsonc"), settings)
	write(t, filepath.Join(directory, "profiles/other/sentinel"), "keep\n")

	for attempt := 0; attempt < 2; attempt++ {
		if output, err := seed(t, directory); err != nil {
			t.Fatalf("setup: %v: %s", err, output)
		}
	}

	requireBytes(t, filepath.Join(directory, "config.jsonc"), settings)
	requireBytes(t, filepath.Join(directory, "profiles/other/sentinel"), "keep\n")

	for _, relative := range []string{
		"devcontainer.json", "tools-agent/install.sh", "tools-agent/release.env",
		"tools-agent/repositories/fedora.repo", "dotfiles-agent/install.sh",
		"dotfiles-agent/target.files/.vimrc", "dotfiles-agent/target.files/.config/devcorator/agent.conf",
	} {
		source, err := os.ReadFile(filepath.Join("../../examples/profiles/agent/.devcontainer", relative))

		if err != nil {
			t.Fatal(err)
		}

		requireBytes(t, filepath.Join(directory, "profiles/agent", relative), string(source))
	}
}

func TestSetupCreatesMissingSettingsAndRefusesConflictsBeforeCopying(t *testing.T) {
	directory := t.TempDir()

	if output, err := seed(t, directory); err != nil {
		t.Fatalf("setup: %v: %s", err, output)
	}

	requireBytes(t, filepath.Join(directory, "config.jsonc"), "{}\n")
	conflicted := t.TempDir()
	path := filepath.Join(conflicted, "profiles/agent/tools-agent/install.sh")
	write(t, path, "do not overwrite\n")
	output, err := seed(t, conflicted)

	if err == nil || !strings.Contains(output, "Profile conflict:") {
		t.Fatalf("expected conflict refusal: %v: %s", err, output)
	}

	requireBytes(t, path, "do not overwrite\n")

	for _, relative := range []string{"config.jsonc", "profiles/agent/devcontainer.json"} {
		if _, err := os.Stat(filepath.Join(conflicted, relative)); !os.IsNotExist(err) {
			t.Fatalf("conflict partially populated %s: %v", relative, err)
		}
	}
}

func TestSetupRefusesDestinationLinks(t *testing.T) {
	directory := t.TempDir()
	outside := t.TempDir()

	if err := os.Symlink(outside, filepath.Join(directory, "profiles")); err != nil {
		t.Fatal(err)
	}

	if output, err := seed(t, directory); err == nil || !strings.Contains(output, "conflict:") {
		t.Fatalf("expected symlink refusal: %v: %s", err, output)
	}

	entries, err := os.ReadDir(outside)

	if err != nil || len(entries) != 0 {
		t.Fatalf("symlink destination changed: %v, %v", entries, err)
	}
}
