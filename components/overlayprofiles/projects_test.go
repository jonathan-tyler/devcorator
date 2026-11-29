package overlayprofiles_test

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/jonathan-tyler/devcorator/components/overlayprofiles"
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

	projects, issues, err := overlayprofiles.DiscoverProjects(root)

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

	if _, err := overlayprofiles.ResolveProject(path, ""); err == nil {
		t.Fatal("nonstandard config guessed a workspace")
	}

	project, err := overlayprofiles.ResolveProject(path, root)

	if err != nil || project.Config != path || project.Workspace != root {
		t.Fatalf("explicit workspace association: %+v %v", project, err)
	}
}

func TestProjectLabelsFallBackWithoutChangingSourceIdentity(t *testing.T) {
	for _, test := range []struct {
		name   string
		member string
		label  string
	}{
		{name: "absent", label: "workspace"},
		{name: "null", member: `,"name":null`, label: "workspace"},
		{name: "number", member: `,"name":42`, label: "workspace"},
		{name: "boolean", member: `,"name":false`, label: "workspace"},
		{name: "object", member: `,"name":{}`, label: "workspace"},
		{name: "array", member: `,"name":["label"]`, label: "workspace"},
		{name: "empty", member: `,"name":""`, label: "workspace"},
		{name: "blank", member: `,"name":" \t\n"`, label: "workspace"},
		{name: "usable", member: `,"name":"  Project name  "`, label: "  Project name  "},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			workspace := filepath.Join(root, "workspace")
			config := filepath.Join(workspace, ".devcontainer.json")
			original := "{ // native JSONC\n\"image\":\"native\"" + test.member + ",}"

			if err := os.Mkdir(workspace, 0700); err != nil {
				t.Fatal(err)
			}

			if err := os.WriteFile(config, []byte(original), 0600); err != nil {
				t.Fatal(err)
			}

			project, err := overlayprofiles.ResolveProject(config, "")

			if err != nil || project.Config != config || project.Workspace != workspace || project.Name != test.label {
				t.Fatalf("label or identity: %+v %v", project, err)
			}

			projects, issues, err := overlayprofiles.DiscoverProjects(root)

			if err != nil || len(issues) != 0 || !reflect.DeepEqual(projects, []overlayprofiles.Project{project}) {
				t.Fatalf("discovery differs from explicit resolution: %+v %v %v", projects, issues, err)
			}

			if data, err := os.ReadFile(config); err != nil || string(data) != original {
				t.Fatalf("source changed: %v", err)
			}
		})
	}
}
