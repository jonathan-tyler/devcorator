package profiles_test

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/jonathan-tyler/devcorator/components/profiles"
)

func TestDiscoveryAssociatesEveryLayoutWithoutEffects(t *testing.T) {
	root := t.TempDir()
	files := map[string]string{
		".devcontainer.json":                         `{"image":"root"}`,
		"nested/.devcontainer/devcontainer.json":     `{"build":{},"name":"same"}`,
		"nested/.devcontainer/one/devcontainer.json": `{"image":"one","name":"same"}`,
		"nested/.devcontainer/two/devcontainer.json": `{"image":"two","name":"same"}`,
		".hidden/ignored project/.devcontainer.json": "{ // native JSONC\n\"image\":\"hidden\",\"initializeCommand\":\"touch forbidden\",}",
		".gitignore":                       ".hidden/\n",
		".git/metadata/.devcontainer.json": `{"image":"metadata"}`,
		"broken/.devcontainer.json":        `{broken`,
		"profile/.devcontainer.json":       `{"features":{}}`,
		"compose/.devcontainer.json":       `{"dockerComposeFile":"compose.yml","service":"app"}`,
		"nonstandard/devcontainer.json":    `{"image":"not-a-layout"}`,
	}

	for relative, text := range files {
		path := filepath.Join(root, relative)

		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(path, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}

	if err := os.Symlink(filepath.Join(root, "nested"), filepath.Join(root, "directory link")); err != nil {
		t.Fatal(err)
	}

	if err := os.Symlink(filepath.Join(root, ".devcontainer.json"), filepath.Join(root, "nested", ".devcontainer.json")); err != nil {
		t.Fatal(err)
	}

	projects, issues, err := profiles.DiscoverProjects(root)

	if err != nil || len(issues) != 3 {
		t.Fatalf("discovery: %v issues=%v", err, issues)
	}

	got := map[string]string{}

	for _, project := range projects {
		config, _ := filepath.Rel(root, project.Config)
		workspace, _ := filepath.Rel(root, project.Workspace)
		got[config] = workspace
	}

	want := map[string]string{
		".devcontainer.json":                         ".",
		"nested/.devcontainer/devcontainer.json":     "nested",
		"nested/.devcontainer/one/devcontainer.json": "nested",
		"nested/.devcontainer/two/devcontainer.json": "nested",
		".hidden/ignored project/.devcontainer.json": ".hidden/ignored project",
	}

	if !reflect.DeepEqual(got, want) {
		t.Fatalf("config-to-project mapping: %v want %v", got, want)
	}

	for relative, original := range files {
		data, err := os.ReadFile(filepath.Join(root, relative))

		if err != nil || string(data) != original {
			t.Fatalf("discovery changed source %s: %v", relative, err)
		}
	}

	if _, err := os.Stat(filepath.Join(root, ".hidden/ignored project/forbidden")); !os.IsNotExist(err) {
		t.Fatal("discovery ran a hook")
	}
}

func TestNonstandardConfigRequiresExplicitWorkspace(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "custom.json")

	if err := os.WriteFile(path, []byte(`{"image":"native"}`), 0600); err != nil {
		t.Fatal(err)
	}

	if _, err := profiles.ResolveProject(path, ""); err == nil {
		t.Fatal("nonstandard config guessed a workspace")
	}

	project, err := profiles.ResolveProject(path, root)

	if err != nil || project.Config != path || project.Workspace != root {
		t.Fatalf("explicit workspace association: %+v %v", project, err)
	}
}
