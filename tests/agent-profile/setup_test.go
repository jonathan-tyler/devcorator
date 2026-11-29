package agentprofile_test

import (
	"encoding/json"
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
	settings := "{ // Preserve unknown settings and an external profiles directory.\n\"overlayProfilesDirectory\":\"/other/profiles\",\n}\n"
	write(t, filepath.Join(directory, "config.jsonc"), settings)
	write(t, filepath.Join(directory, "overlay-profiles/other/sentinel"), "keep\n")

	for attempt := 0; attempt < 2; attempt++ {
		if output, err := seed(t, directory); err != nil {
			t.Fatalf("setup: %v: %s", err, output)
		}
	}

	requireBytes(t, filepath.Join(directory, "config.jsonc"), settings)
	requireBytes(t, filepath.Join(directory, "overlay-profiles/other/sentinel"), "keep\n")

	for _, relative := range []string{
		"devcontainer.json", "features/tools/devcontainer-feature.json",
		"features/tools/install.sh", "features/tools/release.env",
		"features/tools/repositories/fedora.repo", "features/dotfiles/devcontainer-feature.json",
		"features/dotfiles/install.sh", "features/dotfiles/home/.vimrc",
		"features/dotfiles/home/.config/devcorator/agent.conf",
	} {
		source, err := os.ReadFile(filepath.Join("../../examples/profiles/agent", relative))

		if err != nil {
			t.Fatal(err)
		}

		requireBytes(t, filepath.Join(directory, "overlay-profiles/agent", relative), string(source))
	}

	for _, relative := range []string{".devcontainer", "setup.sh", "tools-agent", "dotfiles-agent"} {
		if _, err := os.Lstat(filepath.Join(directory, "overlay-profiles/agent", relative)); !os.IsNotExist(err) {
			t.Fatalf("unexpected installed resource %s: %v", relative, err)
		}
	}
}

func TestSetupCreatesMissingSettingsAndRefusesConflictsBeforeCopying(t *testing.T) {
	directory := t.TempDir()

	if output, err := seed(t, directory); err != nil {
		t.Fatalf("setup: %v: %s", err, output)
	}

	requireBytes(t, filepath.Join(directory, "config.jsonc"), "{}\n")
	conflicted := t.TempDir()
	path := filepath.Join(conflicted, "overlay-profiles/agent/features/tools/install.sh")
	write(t, path, "do not overwrite\n")
	output, err := seed(t, conflicted)

	if err == nil || !strings.Contains(output, "Profile conflict:") {
		t.Fatalf("expected conflict refusal: %v: %s", err, output)
	}

	requireBytes(t, path, "do not overwrite\n")

	for _, relative := range []string{"config.jsonc", "overlay-profiles/agent/devcontainer.json"} {
		if _, err := os.Stat(filepath.Join(conflicted, relative)); !os.IsNotExist(err) {
			t.Fatalf("conflict partially populated %s: %v", relative, err)
		}
	}
}

func TestSetupRefusesDestinationLinks(t *testing.T) {
	for _, relative := range []string{
		"config.jsonc", "overlay-profiles", "overlay-profiles/agent/features",
		"overlay-profiles/agent/features/dotfiles/home",
		"overlay-profiles/agent/features/dotfiles/home/.vimrc",
	} {
		t.Run(relative, func(t *testing.T) {
			directory := t.TempDir()
			outside := t.TempDir()
			link := filepath.Join(directory, relative)

			if err := os.MkdirAll(filepath.Dir(link), 0755); err != nil {
				t.Fatal(err)
			}

			if err := os.Symlink(outside, link); err != nil {
				t.Fatal(err)
			}

			if output, err := seed(t, directory); err == nil || !strings.Contains(output, "conflict:") {
				t.Fatalf("expected symlink refusal: %v: %s", err, output)
			}

			entries, err := os.ReadDir(outside)

			if err != nil || len(entries) != 0 {
				t.Fatalf("symlink destination changed: %v, %v", entries, err)
			}
		})
	}
}

func TestPopulatedProfileKeepsNativeIdentitiesAndOrdering(t *testing.T) {
	directory := t.TempDir()

	if output, err := seed(t, directory); err != nil {
		t.Fatalf("setup: %v: %s", err, output)
	}

	profile := filepath.Join(directory, "overlay-profiles/agent")
	data, err := os.ReadFile(filepath.Join(profile, "devcontainer.json"))

	if err != nil {
		t.Fatal(err)
	}

	var selection struct {
		Name     string                     `json:"name"`
		Features map[string]json.RawMessage `json:"features"`
	}

	if err := json.Unmarshal(data, &selection); err != nil {
		t.Fatal(err)
	}

	if selection.Name != "agent" || len(selection.Features) != 2 {
		t.Fatalf("unexpected agent selection: %s", data)
	}

	for _, feature := range []string{"tools", "dotfiles"} {
		if _, ok := selection.Features["./features/"+feature]; !ok {
			t.Fatalf("missing profile-relative Feature: %s", feature)
		}

		data, err := os.ReadFile(filepath.Join(profile, "features", feature, "devcontainer-feature.json"))

		if err != nil {
			t.Fatal(err)
		}

		var metadata struct {
			ID            string   `json:"id"`
			InstallsAfter []string `json:"installsAfter"`
		}

		if err := json.Unmarshal(data, &metadata); err != nil {
			t.Fatal(err)
		}

		if metadata.ID != feature+"-agent" {
			t.Fatalf("changed native Feature identity: %q", metadata.ID)
		}

		if feature == "dotfiles" && (len(metadata.InstallsAfter) != 1 || metadata.InstallsAfter[0] != "./features/tools") {
			t.Fatalf("dotfiles must follow the selected local tools: %v", metadata.InstallsAfter)
		}
	}
}

func TestSetupRefusesIncompleteResourceDiscovery(t *testing.T) {
	fixture := t.TempDir()
	directory := t.TempDir()
	script, err := os.ReadFile("../../examples/profiles/agent/setup.sh")

	if err != nil {
		t.Fatal(err)
	}

	write(t, filepath.Join(fixture, "setup.sh"), string(script))
	write(t, filepath.Join(fixture, "devcontainer.json"), "{}\n")
	unreadable := filepath.Join(fixture, "features/unreadable")
	write(t, filepath.Join(unreadable, "resource"), "synthetic\n")

	if err := os.Chmod(unreadable, 0000); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		if err := os.Chmod(unreadable, 0755); err != nil {
			t.Error(err)
		}
	})

	command := exec.Command("bash", filepath.Join(fixture, "setup.sh"), directory)
	command.Env = append(os.Environ(), "BASH_ENV=/dev/null", "LC_ALL=C")
	output, err := command.CombinedOutput()

	if err == nil || !strings.Contains(string(output), "Permission denied") ||
		strings.Contains(string(output), "profile ready:") {
		t.Fatalf("expected discovery failure, not readiness: %v: %s", err, output)
	}

	entries, err := os.ReadDir(directory)

	if err != nil || len(entries) != 0 {
		t.Fatalf("failed discovery partially populated configuration: %v, %v", entries, err)
	}
}
