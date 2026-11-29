package overlayprofiles_test

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/jonathan-tyler/devcorator/components/overlayprofiles"
)

func TestOverlayProfileSchemaAndExplicitDirectory(t *testing.T) {
	for _, scenario := range []struct {
		name, definition, failure string
	}{
		{"features only", `{"features":{}}`, ""},
		{"runtime mounts", `{"features":{},"mounts":["type=bind,source=/synthetic,target=/data,readonly"]}`, ""},
		{"native JSONC", "{/* comment */\"features\":{},\"name\":\"spaces and quotes\",}", ""},
		{"required features", `{"name":"empty"}`, "requires native features"},
		{"null features", `{"features":null}`, "features must be an object"},
		{"invalid name", `{"name":42,"features":{}}`, "name must be a string"},
		{"unsupported field", `{"features":{},"unexpected":true}`, "unsupported overlay profile field"},
		{"unsupported hook", `{"features":{},"postCreateCommand":"false"}`, "unsupported overlay profile field"},
		{"unsupported build", `{"features":{},"build":{}}`, "unsupported overlay profile field"},
		{"native null value", `{"features":{"example.test/features/a:1":null}}`, ""},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			folder := t.TempDir()
			writeFile(t, filepath.Join(folder, "devcontainer.json"), scenario.definition, 0600)
			profile, err := overlayprofiles.ResolveOverlayProfile(folder)

			if scenario.failure != "" {
				if err == nil || !strings.Contains(err.Error(), scenario.failure) {
					t.Fatalf("expected %q: %v", scenario.failure, err)
				}
			} else if err != nil || profile.Folder != folder || profile.Name == "" {
				t.Fatalf("profile identity: %+v %v", profile, err)
			}
		})
	}
}

func TestOverlayProfileCollectionIsImmediateAndIsolatesInvalidEntries(t *testing.T) {
	collection := t.TempDir()
	writeFile(t, filepath.Join(collection, "container", "nested", "devcontainer.json"), `{"features":{}}`, 0600)
	writeFile(t, filepath.Join(collection, "invalid", "devcontainer.json"), `{"features":null}`, 0600)
	writeFile(t, filepath.Join(collection, "devcontainer.json"), `{"features":{}}`, 0600)
	writeFile(t, filepath.Join(collection, "one", "devcontainer.json"), `{"name":"same name","features":{}}`, 0600)
	writeFile(t, filepath.Join(collection, "two", "devcontainer.json"), `{"name":"same name","features":{},"mounts":[{"type":"volume","target":"/data"}]}`, 0600)
	selected, issues, err := overlayprofiles.DiscoverOverlayProfiles(collection)

	if err != nil || len(selected) != 2 || len(issues) != 1 || selected[0].Folder == selected[1].Folder || selected[0].Name != selected[1].Name {
		t.Fatalf("collection identities/isolation: %v %v %v", selected, issues, err)
	}
}
