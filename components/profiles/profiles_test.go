package profiles_test

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jonathan-tyler/devcorator/components/profiles"
)

func writeFile(t *testing.T, path, text string, mode os.FileMode) {
	t.Helper()

	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(path, []byte(text), mode); err != nil {
		t.Fatal(err)
	}
}

func TestProfileValidationPrecedesFacilities(t *testing.T) {
	t.Setenv("PATH", "/nonexistent")

	for _, scenario := range []struct{ name, fragment, want string }{
		{"malformed", `{"features":`, "parse"},
		{"no features", `{"name":"profile"}`, "requires native features"},
		{"null features", `{"features":null}`, "features must be an object"},
		{"wrong options", `{"features":{"./proof":42}}`, "native boolean, string or object"},
		{"image override", `{"features":{},"image":"unexpected"}`, "unsupported profile field"},
		{"native JSONC", "{/* comment */\"features\":{\"ghcr.io/example/features/proof:1\":{\"enabled\":true,},},}", "required @devcontainers/cli 0.90.0"},
		{"string escapes", `{"name":"/*not a comment*/ https://example.test/\\\"", "features":{}}`, "required @devcontainers/cli 0.90.0"},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			workspace, profile := t.TempDir(), t.TempDir()
			writeFile(t, filepath.Join(profile, "devcontainer.json"), scenario.fragment, 0600)
			_, err := profiles.CreateNativeProfilesComponent(io.Discard).Apply(context.Background(), profiles.ProfilesApplyRequest{
				WorkspaceFolder: workspace, ProfileFolder: profile,
			})

			if err == nil || !strings.Contains(err.Error(), scenario.want) {
				t.Fatalf("expected %s before facilities: %v", scenario.want, err)
			}
		})
	}
}

func TestNativeProfileRejectsInvalidLocalOrdering(t *testing.T) {
	for _, root := range []string{"project", "profile"} {
		for _, metadata := range []string{
			`{"id":"proof","installsAfter":null}`,
			`{"id":"proof","installsAfter":[null]}`,
			`{"id":"proof","installsAfter":"./support"}`,
			`{"id":"proof","installsAfter":[42]}`,
			`{"id":"proof","installsAfter":`,
		} {
			t.Run(root+"/"+metadata, func(t *testing.T) {
				bin, workspace, profile, temporary := t.TempDir(), t.TempDir(), t.TempDir(), t.TempDir()
				t.Setenv("PATH", bin)
				t.Setenv("TMPDIR", temporary)
				t.Setenv("PROFILE_TEST_EXISTING", "")
				t.Setenv("PROFILE_TEST_AUTH", "")

				for _, tool := range []string{"podman", "devcontainer"} {
					data, err := os.ReadFile(filepath.Join("tests", "fixtures", "native-tools", tool))

					if err != nil {
						t.Fatal(err)
					}

					writeFile(t, filepath.Join(bin, tool), string(data), 0700)
				}

				projectConfig := `{"image":"example.test/project:1"}`
				profileConfig := `{"features":{}}`
				folder := profile

				if root == "project" {
					projectConfig = `{"image":"example.test/project:1","features":{"./proof":{}}}`
					folder = filepath.Join(workspace, ".devcontainer")
				} else {
					profileConfig = `{"features":{"./proof":{}}}`
				}

				writeFile(t, filepath.Join(workspace, ".devcontainer", "devcontainer.json"), projectConfig, 0600)
				writeFile(t, filepath.Join(profile, "devcontainer.json"), profileConfig, 0600)
				path := filepath.Join(folder, "proof", "devcontainer-feature.json")
				writeFile(t, path, metadata, 0600)
				_, err := profiles.CreateNativeProfilesComponent(io.Discard).Apply(context.Background(), profiles.ProfilesApplyRequest{
					WorkspaceFolder: workspace, ProfileFolder: profile,
				})

				if err == nil || !strings.Contains(err.Error(), "stage local Feature ordering") {
					t.Fatalf("expected actionable local ordering failure, got %v", err)
				}

				entries, err := os.ReadDir(temporary)

				if err != nil || len(entries) != 0 {
					t.Fatalf("failed staging retained partial state: %v %v", entries, err)
				}

				original, err := os.ReadFile(path)

				if err != nil || string(original) != metadata {
					t.Fatalf("invalid source was modified: %s %v", original, err)
				}
			})
		}
	}
}

func TestUnreadableProfile(t *testing.T) {
	workspace, profile := t.TempDir(), t.TempDir()
	writeFile(t, filepath.Join(profile, "devcontainer.json"), `{"features":{}}`, 0000)
	_, err := profiles.CreateNativeProfilesComponent(io.Discard).Apply(context.Background(), profiles.ProfilesApplyRequest{
		WorkspaceFolder: workspace, ProfileFolder: profile,
	})

	if err == nil || !strings.Contains(err.Error(), "permission denied") {
		t.Fatalf("expected unreadable profile diagnostic: %v", err)
	}
}

func TestNativeProfileCreateAndReuse(t *testing.T) {
	bin, workspace, profile, temporary := t.TempDir(), t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv("PATH", bin)
	t.Setenv("TMPDIR", temporary)
	t.Setenv("PROFILE_TEST_EXISTING", "")
	t.Setenv("PROFILE_TEST_AUTH", "")

	for _, tool := range []string{"podman", "devcontainer"} {
		data, err := os.ReadFile(filepath.Join("tests", "fixtures", "native-tools", tool))

		if err != nil {
			t.Fatal(err)
		}

		writeFile(t, filepath.Join(bin, tool), string(data), 0700)
	}

	writeFile(t, filepath.Join(workspace, ".devcontainer", "devcontainer.json"), `{"image":"example.test/project@sha256:fixed","remoteUser":"nonroot","postStartCommand":"echo ready","features":{"./ordered":{},"./support":{}}}`, 0600)
	writeFile(t, filepath.Join(workspace, ".devcontainer", "devcontainer-lock.json"), `{"features":{}}`, 0600)
	writeFile(t, filepath.Join(workspace, ".devcontainer", "ordered", "devcontainer-feature.json"), `{"id":"project-ordered","installsAfter":["./support"]}`, 0600)
	writeFile(t, filepath.Join(workspace, ".devcontainer", "support", "devcontainer-feature.json"), `{"id":"project-support"}`, 0600)
	writeFile(t, filepath.Join(profile, "devcontainer.json"), `{"features":{"./proof":{"enabled":true},"./support":{},"example.test/features/remote:1":{}}}`, 0600)

	profileMetadata := `{"id":"profile-proof","installsAfter":["./support","example.test/features/remote:1","./not-selected"],"description":"Preserve other metadata"}`

	writeFile(t, filepath.Join(profile, "proof", "devcontainer-feature.json"), profileMetadata, 0600)
	writeFile(t, filepath.Join(profile, "support", "devcontainer-feature.json"), `{"id":"profile-support"}`, 0600)
	writeFile(t, filepath.Join(profile, "proof", "resource.txt"), "profile-relative bytes", 0600)
	component := profiles.CreateNativeProfilesComponent(io.Discard)
	request := profiles.ProfilesApplyRequest{WorkspaceFolder: workspace, ProfileFolder: profile}
	environment, err := component.Apply(context.Background(), request)

	if err != nil || environment.Reused || environment.ContainerID != "controlled-container" || environment.WorkspaceFolder != workspace {
		t.Fatalf("fresh creation: %+v %v", environment, err)
	}

	data, err := os.ReadFile(environment.EffectiveConfig)

	if err != nil {
		t.Fatal(err)
	}

	var effective map[string]any

	if err := json.Unmarshal(data, &effective); err != nil {
		t.Fatal(err)
	}

	if effective["image"] != "example.test/project@sha256:fixed" || effective["remoteUser"] != "nonroot" || effective["postStartCommand"] != "echo ready" {
		t.Fatalf("project semantics changed: %s", data)
	}

	features := effective["features"].(map[string]any)
	localReference := ""
	references := map[string]string{}
	dependencies := map[string][]string{}

	for reference := range features {
		if strings.HasPrefix(reference, "./") {
			metadata, err := os.ReadFile(filepath.Join(filepath.Dir(environment.EffectiveConfig), reference, "devcontainer-feature.json"))

			if err != nil {
				t.Fatal(err)
			}

			var feature struct {
				ID            string
				InstallsAfter []string
				Description   string
			}

			if err := json.Unmarshal(metadata, &feature); err != nil {
				t.Fatal(err)
			}

			references[feature.ID] = reference
			dependencies[feature.ID] = feature.InstallsAfter

			if feature.ID == "profile-proof" {
				localReference = reference

				if feature.Description != "Preserve other metadata" {
					t.Fatalf("unrelated Feature metadata changed: %s", metadata)
				}
			}
		}
	}

	for _, scenario := range []struct{ feature, dependency string }{
		{"project-ordered", "project-support"}, {"profile-proof", "profile-support"},
	} {
		got := dependencies[scenario.feature]

		if len(got) == 0 || references[scenario.dependency] == "" || got[0] != references[scenario.dependency] {
			t.Fatalf("local Feature order lost or crossed source roots: %s after %s: %v", scenario.feature, scenario.dependency, got)
		}
	}

	if got := dependencies["profile-proof"]; len(got) != 3 || got[1] != "example.test/features/remote:1" || got[2] != "./not-selected" {
		t.Fatalf("unmapped ordering references changed: %v", got)
	}

	unchanged, err := os.ReadFile(filepath.Join(profile, "proof", "devcontainer-feature.json"))

	if err != nil || string(unchanged) != profileMetadata {
		t.Fatalf("source metadata changed: %s %v", unchanged, err)
	}

	if localReference == "" || features["example.test/features/remote:1"] == nil {
		t.Fatalf("native local/OCI selections missing: %v", features)
	}

	resource, err := os.ReadFile(filepath.Join(filepath.Dir(environment.EffectiveConfig), localReference, "resource.txt"))

	if err != nil || string(resource) != "profile-relative bytes" {
		t.Fatalf("profile-relative source: %q %v", resource, err)
	}

	t.Setenv("PROFILE_TEST_EXISTING", environment.EffectiveWorkspace)
	writeFile(t, filepath.Join(profile, "devcontainer.json"), `{"features":{"./unavailable":{}}}`, 0600)
	reused, err := component.Apply(context.Background(), request)

	if err != nil || !reused.Reused || reused != (profiles.ProfilesEnvironment{
		ContainerID: environment.ContainerID, WorkspaceFolder: workspace,
		EffectiveWorkspace: environment.EffectiveWorkspace, EffectiveConfig: environment.EffectiveConfig, Reused: true,
	}) {
		t.Fatalf("reuse must retain the existing identity and effective state: %+v %v", reused, err)
	}

	t.Setenv("PROFILE_TEST_AUTH", "another-binding")
	_, err = component.Apply(context.Background(), request)

	if err == nil || !strings.Contains(err.Error(), "reuse is not an update") {
		t.Fatalf("changed binding accepted: %v", err)
	}
}
