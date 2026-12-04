package overlayprofiles_test

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/jonathan-tyler/devcorator/components/overlayprofiles"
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

func TestOverlayProfileValidationPrecedesFacilities(t *testing.T) {
	t.Setenv("PATH", "/nonexistent")

	for _, scenario := range []struct{ name, fragment, want string }{
		{"malformed", `{"features":`, "parse"},
		{"no features", `{"name":"profile"}`, "requires native features"},
		{"null features", `{"features":null}`, "features must be an object"},
		{"unsupported build", `{"features":{},"build":{}}`, "unsupported overlay profile field"},
		{"null overlay profile name", `{"name":null,"features":{}}`, "overlay profile name must be a string"},
		{"numeric overlay profile name", `{"name":42,"features":{}}`, "overlay profile name must be a string"},
		{"array features", `{"features":[]}`, "features must be an object"},
		{"scalar features", `{"features":42}`, "features must be an object"},
		{"image override", `{"features":{},"image":"unexpected"}`, "unsupported overlay profile field"},
		{"null mounts", `{"features":{},"mounts":null}`, "mounts must be an array"},
		{"object mounts", `{"features":{},"mounts":{}}`, "mounts must be an array"},
		{"scalar entry", `{"features":{},"mounts":[42]}`, "mounts[0]"},
		{"array entry", `{"features":{},"mounts":[[]]}`, "native string or object"},
		{"null entry", `{"features":{},"mounts":[null]}`, "native string or object"},
		{"empty string", `{"features":{},"mounts":[""]}`, "mount string"},
		{"unassessable destination", `{"features":{},"mounts":["type=bind,source=/synthetic"]}`, "cannot assess mount without a destination"},
		{"ambiguous destinations", `{"features":{},"mounts":["type=bind,target=/one,dst=/two"]}`, "cannot assess differing repeated mount destinations"},
		{"object missing type", `{"features":{},"mounts":[{"target":"/data"}]}`, "type must be bind or volume"},
		{"object bad type", `{"features":{},"mounts":[{"type":"tmpfs","target":"/data"}]}`, "type must be bind or volume"},
		{"object missing target", `{"features":{},"mounts":[{"type":"bind"}]}`, "nonempty native target"},
		{"object nonstring source", `{"features":{},"mounts":[{"type":"bind","source":false,"target":"/data"}]}`, "fields must be strings"},
		{"object readonly", `{"features":{},"mounts":[{"type":"bind","target":"/data","readonly":true}]}`, "only type, source and target"},
		{"object readOnly", `{"features":{},"mounts":[{"type":"bind","target":"/data","readOnly":true}]}`, "only type, source and target"},
		{"empty mounts", `{"features":{},"mounts":[]}`, "required @devcontainers/cli 0.91.0"},
		{"anonymous volume", `{"features":{},"mounts":[{"type":"volume","target":"/data"}]}`, "required @devcontainers/cli 0.91.0"},
		{"native JSONC", "{/* comment */\"features\":{\"ghcr.io/example/features/proof:1\":{\"enabled\":true,},},}", "required @devcontainers/cli 0.91.0"},
		{"string escapes", `{"name":"/*not a comment*/ https://example.test/\\\"", "features":{}}`, "required @devcontainers/cli 0.91.0"},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			workspace, profile := t.TempDir(), t.TempDir()
			writeFile(t, filepath.Join(profile, "devcontainer.json"), scenario.fragment, 0600)
			writeFile(t, filepath.Join(workspace, ".devcontainer.json"), `{"image":"synthetic"}`, 0600)
			_, err := overlayprofiles.CreateNativeOverlayProfilesComponent(io.Discard).Apply(context.Background(), overlayprofiles.OverlayProfilesApplyRequest{
				WorkspaceFolder: workspace, OverlayProfileFolder: profile,
			})

			if err == nil || !strings.Contains(err.Error(), scenario.want) {
				t.Fatalf("expected %s before facilities: %v", scenario.want, err)
			}
		})
	}
}

func TestNativeOverlayProfileDelegatesUntouchedMetadata(t *testing.T) {
	for _, root := range []string{"project", "profile"} {
		for _, metadata := range []string{
			`{"id":"proof","installsAfter":null}`,
			`{"id":"proof","installsAfter":[null]}`,
			`{"id":"proof","installsAfter":"./support"}`,
			`{"id":"proof","installsAfter":[42]}`,
			`{"id":"proof","installsAfter":`,
			"{/* retain formatting */\n\"future\": {\"enabled\":true,}, \"installsAfter\": [\"./unselected\",\"example.test/features/remote:1\",], \"id\":\"proof\",}\n",
			`{"installsAfter":[null,42,{"future":"./proof"}],"unknown":true}`,
			`["native metadata shape"]`,
		} {
			t.Run(root+"/"+metadata, func(t *testing.T) {
				bin, workspace, profile, temporary := t.TempDir(), t.TempDir(), t.TempDir(), t.TempDir()
				t.Setenv("PATH", bin)
				t.Setenv("TMPDIR", temporary)
				t.Setenv("OVERLAY_PROFILE_TEST_EXISTING", "")
				t.Setenv("OVERLAY_PROFILE_TEST_AUTH", "")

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
				environment, err := overlayprofiles.CreateNativeOverlayProfilesComponent(io.Discard).Apply(context.Background(), overlayprofiles.OverlayProfilesApplyRequest{
					WorkspaceFolder: workspace, OverlayProfileFolder: profile,
				})

				if err != nil {
					t.Fatalf("metadata validity belongs to native handling: %v", err)
				}

				data, err := os.ReadFile(environment.EffectiveConfig)

				if err != nil {
					t.Fatal(err)
				}

				var effective struct {
					Features map[string]json.RawMessage
				}

				if err := json.Unmarshal(data, &effective); err != nil || len(effective.Features) != 1 {
					t.Fatalf("staged selection: %s %v", data, err)
				}

				for reference := range effective.Features {
					staged, err := os.ReadFile(filepath.Join(filepath.Dir(environment.EffectiveConfig), reference, "devcontainer-feature.json"))

					if err != nil || string(staged) != metadata {
						t.Fatalf("untouched metadata bytes changed: %q %v", staged, err)
					}
				}

				original, err := os.ReadFile(path)

				if err != nil || string(original) != metadata {
					t.Fatalf("invalid source was modified: %s %v", original, err)
				}
			})
		}
	}
}

func TestUnreadableOverlayProfile(t *testing.T) {
	workspace, profile := t.TempDir(), t.TempDir()
	writeFile(t, filepath.Join(profile, "devcontainer.json"), `{"features":{}}`, 0000)
	_, err := overlayprofiles.CreateNativeOverlayProfilesComponent(io.Discard).Apply(context.Background(), overlayprofiles.OverlayProfilesApplyRequest{
		WorkspaceFolder: workspace, OverlayProfileFolder: profile,
	})

	if err == nil || !strings.Contains(err.Error(), "permission denied") {
		t.Fatalf("expected unreadable profile diagnostic: %v", err)
	}
}

func TestPreparationPreservesNativeFeatureReferences(t *testing.T) {
	for _, source := range []string{"project", "profile", "additional"} {
		t.Run(source, func(t *testing.T) {
			workspace, profile := t.TempDir(), t.TempDir()
			features := map[string]any{
				"https://example.test/releases/devcontainer-feature-proof.tgz?version=1#archive": map[string]any{"mode": "exact"},
				"https://example.test/not-an-archive":                                            false,
				"example.test/features/proof:1":                                                  true,
				"example.test/features/proof:2":                                                  "two",
				"opaque-native-reference":                                                        map[string]any{},
				"custom://native/reference":                                                      true,
				"/native/rejects/absolute-local":                                                 true,
			}

			encoded, err := json.Marshal(features)

			if err != nil {
				t.Fatal(err)
			}

			projectConfig := `{"image":"example.test/project:1","features":{}}`
			profileConfig := `{"features":{}}`
			request := overlayprofiles.OverlayProfilesApplyRequest{WorkspaceFolder: workspace, OverlayProfileFolder: profile}

			switch source {
			case "project":
				projectConfig = `{"image":"example.test/project:1","features":` + string(encoded) + `}`
			case "profile":
				profileConfig = `{"features":` + string(encoded) + `}`
			case "additional":
				request.AdditionalInputs = []string{string(encoded)}
			}

			config := filepath.Join(workspace, ".devcontainer.json")
			fragment := filepath.Join(profile, "devcontainer.json")
			writeFile(t, config, projectConfig, 0600)
			writeFile(t, fragment, profileConfig, 0600)
			effective, additional, release, err := overlayprofiles.PrepareCommand(context.Background(), request, io.Discard)
			defer release()

			if err != nil {
				t.Fatal(err)
			}

			data, err := os.ReadFile(effective.Config)

			if err != nil {
				t.Fatal(err)
			}

			var observed struct{ Features map[string]any }

			if err := json.Unmarshal(data, &observed); err != nil || !reflect.DeepEqual(observed.Features, features) {
				t.Fatalf("native reference identity/options changed: %s %v", data, err)
			}

			if source != "project" {
				var forwarded map[string]any

				if err := json.Unmarshal([]byte(additional), &forwarded); err != nil || !reflect.DeepEqual(forwarded, features) {
					t.Fatalf("additional references changed: %s %v", additional, err)
				}
			}

			for path, original := range map[string]string{config: projectConfig, fragment: profileConfig} {
				data, err := os.ReadFile(path)

				if err != nil || string(data) != original {
					t.Fatalf("source changed: %s %v", path, err)
				}
			}
		})
	}
}

func TestNativeOverlayProfileCreateAndReuse(t *testing.T) {
	bin, workspace, profile, temporary := t.TempDir(), t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv("PATH", bin)
	t.Setenv("TMPDIR", temporary)
	t.Setenv("OVERLAY_PROFILE_TEST_EXISTING", "")
	t.Setenv("OVERLAY_PROFILE_TEST_AUTH", "")

	for _, tool := range []string{"podman", "devcontainer"} {
		data, err := os.ReadFile(filepath.Join("tests", "fixtures", "native-tools", tool))

		if err != nil {
			t.Fatal(err)
		}

		writeFile(t, filepath.Join(bin, tool), string(data), 0700)
	}

	writeFile(t, filepath.Join(workspace, ".devcontainer", "devcontainer.json"), `{"image":"example.test/project@sha256:fixed","remoteUser":"nonroot","postStartCommand":"echo ready","features":{"./ordered":{},"./support":{}}}`, 0600)
	writeFile(t, filepath.Join(workspace, ".devcontainer", "devcontainer-lock.json"), `{"features":{}}`, 0600)
	projectMetadata := "{\n  \"id\":\"project-ordered\", \"installsAfter\": [ \"./support\" ], \"future\": {\"ref\":\"./support\"}\n}\n"

	writeFile(t, filepath.Join(workspace, ".devcontainer", "ordered", "devcontainer-feature.json"), projectMetadata, 0600)
	writeFile(t, filepath.Join(workspace, ".devcontainer", "support", "devcontainer-feature.json"), `{"id":"project-support"}`, 0600)
	writeFile(t, filepath.Join(profile, "devcontainer.json"), `{"features":{"./proof":{"enabled":true},"./support":{},"example.test/features/remote:1":{}}}`, 0600)

	profileMetadata := "{\n\t\"future\":{\"ref\":\"./support\"}, \"id\":\"profile-proof\",\n\t\"installsAfter\":[ \"./supp\\u006frt\", \"example.test/features/remote:1\", \"./not-selected\" ],\n\t\"description\":\"Preserve other metadata\"\n}\n"

	writeFile(t, filepath.Join(profile, "proof", "devcontainer-feature.json"), profileMetadata, 0600)
	writeFile(t, filepath.Join(profile, "support", "devcontainer-feature.json"), `{"id":"profile-support"}`, 0600)
	writeFile(t, filepath.Join(profile, "proof", "resource.txt"), "profile-relative bytes", 0600)
	component := overlayprofiles.CreateNativeOverlayProfilesComponent(io.Discard)
	arguments := filepath.Join(t.TempDir(), "arguments.txt")

	t.Setenv("OVERLAY_PROFILE_TEST_ARGUMENTS", arguments)

	request := overlayprofiles.OverlayProfilesApplyRequest{WorkspaceFolder: workspace, OverlayProfileFolder: profile,
		Arguments: []string{"--buildkit=never", "--mount-workspace-git-root=false"}}

	environment, err := component.Apply(context.Background(), request)

	if err != nil || environment.Reused || environment.ContainerID != "controlled-container" || environment.WorkspaceFolder != workspace {
		t.Fatalf("fresh creation: %+v %v", environment, err)
	}

	forwarded, err := os.ReadFile(arguments)

	if err != nil || strings.Count(string(forwarded), "--buildkit=never\n") != 1 || strings.Count(string(forwarded), "--mount-workspace-git-root=false\n") != 1 {
		t.Fatalf("native options duplicated: %s %v", forwarded, err)
	}

	if !strings.Contains(string(forwarded), "--id-label\ndevcorator.overlay_profile_folder="+profile+"\n") {
		t.Fatalf("overlay profile folder identity not forwarded: %s", forwarded)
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

	for _, scenario := range []struct{ feature, dependency, original, token string }{
		{"project-ordered", "project-support", projectMetadata, `"./support"`},
		{"profile-proof", "profile-support", profileMetadata, `"./supp\u006frt"`},
	} {
		replacement, _ := json.Marshal(references[scenario.dependency])
		want := strings.Replace(scenario.original, scenario.token, string(replacement), 1)
		staged, err := os.ReadFile(filepath.Join(filepath.Dir(environment.EffectiveConfig), references[scenario.feature], "devcontainer-feature.json"))

		if err != nil || string(staged) != want {
			t.Fatalf("rewrite changed unrelated metadata bytes: got %q want %q: %v", staged, want, err)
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

	t.Setenv("OVERLAY_PROFILE_TEST_EXISTING", environment.EffectiveWorkspace)
	writeFile(t, filepath.Join(profile, "devcontainer.json"), `{"features":{"./unavailable":{}}}`, 0600)
	reused, err := component.Apply(context.Background(), request)

	if err != nil || !reused.Reused || reused != (overlayprofiles.OverlayProfilesEnvironment{
		ContainerID: environment.ContainerID, WorkspaceFolder: workspace,
		EffectiveWorkspace: environment.EffectiveWorkspace, EffectiveConfig: environment.EffectiveConfig, Reused: true,
	}) {
		t.Fatalf("reuse must retain the existing identity and effective state: %+v %v", reused, err)
	}

	t.Setenv("OVERLAY_PROFILE_TEST_AUTH", "another-binding")
	_, err = component.Apply(context.Background(), request)

	if err == nil || !strings.Contains(err.Error(), "reuse is not an update") {
		t.Fatalf("changed binding accepted: %v", err)
	}
}

func TestNativeStartupOptionsRemainScalar(t *testing.T) {
	for _, scenario := range []struct {
		name      string
		arguments []string
		build     string
		mount     string
	}{
		{"default build transport is native", nil, "", "--mount-workspace-git-root=false\n"},
		{"inline", []string{"--buildkit=never", "--mount-workspace-git-root=false"}, "--buildkit=never\n", "--mount-workspace-git-root=false\n"},
		{"separate", []string{"--buildkit", "auto", "--mount-workspace-git-root", "true"}, "--buildkit\nauto\n", "--mount-workspace-git-root\ntrue\n"},
		{"negative", []string{"--no-mount-workspace-git-root"}, "", "--no-mount-workspace-git-root\n"},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			bin, workspace, profile := t.TempDir(), t.TempDir(), t.TempDir()
			arguments := filepath.Join(t.TempDir(), "arguments.txt")

			t.Setenv("PATH", bin)
			t.Setenv("OVERLAY_PROFILE_TEST_EXISTING", "")
			t.Setenv("OVERLAY_PROFILE_TEST_AUTH", "")
			t.Setenv("OVERLAY_PROFILE_TEST_ARGUMENTS", arguments)
			t.Setenv("TMPDIR", t.TempDir())

			for _, tool := range []string{"podman", "devcontainer"} {
				data, err := os.ReadFile(filepath.Join("tests", "fixtures", "native-tools", tool))

				if err != nil {
					t.Fatal(err)
				}

				writeFile(t, filepath.Join(bin, tool), string(data), 0700)
			}

			writeFile(t, filepath.Join(workspace, ".devcontainer.json"), `{"image":"example.test/project:1"}`, 0600)
			writeFile(t, filepath.Join(profile, "devcontainer.json"), `{"features":{}}`, 0600)
			_, err := overlayprofiles.CreateNativeOverlayProfilesComponent(io.Discard).Apply(context.Background(), overlayprofiles.OverlayProfilesApplyRequest{
				WorkspaceFolder: workspace, OverlayProfileFolder: profile, Arguments: scenario.arguments,
			})

			if err != nil {
				t.Fatal(err)
			}

			forwarded, err := os.ReadFile(arguments)
			text := string(forwarded)
			wantBuildOptions := 0

			if scenario.build != "" {
				wantBuildOptions = 1
			}

			if err != nil || strings.Count(text, "--buildkit") != wantBuildOptions || strings.Count(text, "-mount-workspace-git-root") != 1 || !strings.Contains(text, scenario.build) || !strings.Contains(text, scenario.mount) {
				t.Fatalf("native scalar option values lost: %s %v", text, err)
			}
		})
	}
}
