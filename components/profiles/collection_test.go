package profiles_test

import (
	"path/filepath"
	"testing"

	"github.com/jonathan-tyler/devcorator/components/profiles"
)

func TestProfileCollectionFiltersByLaunchMode(t *testing.T) {
	collection := t.TempDir()

	for _, entry := range []struct{ folder, definition string }{
		{"absent", `{"name":"same name","features":{}}`},
		{"false", `{"features":{},"customizations":{"devcorator":{"portableOnly":false}}}`},
		{"true", `{"name":"same name","image":"example.test/base:1","features":{},"customizations":{"devcorator":{"portableOnly":true}}}`},
	} {
		writeFile(t, filepath.Join(collection, entry.folder, "devcontainer.json"), entry.definition, 0600)
	}

	project, issues, err := profiles.DiscoverProfiles(collection, profiles.ProjectMode)

	if err != nil || len(issues) != 1 || len(project) != 2 || filepath.Base(project[0].Folder) != "absent" || filepath.Base(project[1].Folder) != "false" {
		t.Fatalf("project eligibility: %v %v %v", project, issues, err)
	}

	portable, _, err := profiles.DiscoverProfiles(collection, profiles.PortableMode)

	if err != nil || len(portable) != 1 || portable[0].Name != "same name" || filepath.Base(portable[0].Folder) != "true" {
		t.Fatalf("portable image eligibility: %v %v", portable, err)
	}

	if _, err := profiles.ResolveProfile(filepath.Join(collection, "true"), profiles.ProjectMode); err == nil {
		t.Fatal("explicit selection bypassed portable-only policy")
	}
}

func TestProfileParsingAndExplicitEligibility(t *testing.T) {
	for _, scenario := range []struct {
		name       string
		definition string
		portable   bool
		valid      bool
	}{
		{"absent in portable", `{"image":"example.test/base:1","features":{}}`, true, true},
		{"false in portable", `{"image":"example.test/base:1","features":{},"customizations":{"devcorator":{"portableOnly":false}}}`, true, true},
		{"true in portable", `{"image":"example.test/base:1","features":{},"customizations":{"devcorator":{"portableOnly":true}}}`, true, true},
		{"image ignored in project", `{"image":"example.test/base:1","features":{}}`, false, true},
		{"missing image", `{"features":{}}`, true, false},
		{"blank image", `{"image":" ","features":{}}`, true, false},
		{"null image", `{"image":null,"features":{}}`, false, false},
		{"wrong image type", `{"image":42,"features":{}}`, false, false},
		{"null customizations", `{"features":{},"customizations":null}`, false, false},
		{"null owner", `{"features":{},"customizations":{"devcorator":null}}`, false, false},
		{"null portableOnly", `{"features":{},"customizations":{"devcorator":{"portableOnly":null}}}`, false, false},
		{"string portableOnly", `{"features":{},"customizations":{"devcorator":{"portableOnly":"false"}}}`, false, false},
		{"unknown customization", `{"features":{},"customizations":{"devcorator":{"unexpected":true}}}`, false, false},
		{"unsupported hook", `{"features":{},"postCreateCommand":"false"}`, false, false},
		{"unsupported build", `{"features":{},"build":{}}`, false, false},
		{"native JSONC", "{/* comment */\"features\":{},\"name\":\"spaces and \\\"quotes\\\"\",}", false, true},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			folder := t.TempDir()
			writeFile(t, filepath.Join(folder, "devcontainer.json"), scenario.definition, 0600)
			mode := profiles.ProjectMode

			if scenario.portable {
				mode = profiles.PortableMode
			}

			_, err := profiles.ResolveProfile(folder, mode)

			if (err == nil) != scenario.valid {
				t.Fatalf("valid=%v: %v", scenario.valid, err)
			}
		})
	}
}

func TestProfileCollectionIsImmediateAndReadOnly(t *testing.T) {
	collection := t.TempDir()
	writeFile(t, filepath.Join(collection, "container", "nested", "devcontainer.json"), `{"features":{}}`, 0600)
	writeFile(t, filepath.Join(collection, "invalid", "devcontainer.json"), `{"features":null}`, 0600)
	writeFile(t, filepath.Join(collection, "devcontainer.json"), `{"features":{}}`, 0600)
	selected, issues, err := profiles.DiscoverProfiles(collection, profiles.ProjectMode)

	if err != nil || len(selected) != 0 || len(issues) != 2 {
		t.Fatalf("collection recursed or accepted invalid profile: %v %v %v", selected, issues, err)
	}
}
