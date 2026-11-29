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

func TestOverlayProfileRuntimeMountsPreserveNativeDeclarations(t *testing.T) {
	workspace, profile := t.TempDir(), t.TempDir()
	project := `{"image":"synthetic","mounts":["type=volume,source=project-cache,target=/cache"]}`
	fragment := `{"features":{},"mounts":["source=./caller-data,target=/data,type=bind,readonly",{"type":"volume","source":"named-data","target":"/named"}]}`
	config := filepath.Join(workspace, ".devcontainer.json")
	profileConfig := filepath.Join(profile, "devcontainer.json")

	writeFile(t, config, project, 0600)
	writeFile(t, profileConfig, fragment, 0600)
	definition, _, release, err := overlayprofiles.PrepareCommand(context.Background(), overlayprofiles.OverlayProfilesApplyRequest{
		WorkspaceFolder: workspace, OverlayProfileFolder: profile,
	}, io.Discard)
	defer release()

	if err != nil {
		t.Fatal(err)
	}

	data, err := os.ReadFile(definition.Config)

	if err != nil {
		t.Fatal(err)
	}

	var effective map[string]any

	if err := json.Unmarshal(data, &effective); err != nil {
		t.Fatal(err)
	}

	want := []any{"type=volume,source=project-cache,target=/cache", "source=./caller-data,target=/data,type=bind,readonly", map[string]any{"type": "volume", "source": "named-data", "target": "/named"}}

	if !reflect.DeepEqual(effective["mounts"], want) {
		t.Fatalf("native declarations changed: %#v", effective["mounts"])
	}

	for path, want := range map[string]string{config: project, profileConfig: fragment} {
		data, err := os.ReadFile(path)

		if err != nil || string(data) != want {
			t.Fatalf("source modified: %s: %v", path, err)
		}
	}
}

func TestOverlayProfileMountOmissionDuplicatesAndNestedDestinations(t *testing.T) {
	for _, scenario := range []struct{ name, project, profile, want string }{
		{"omitted", `{"mounts":["type=volume,source=project,target=/cache"]}`, `{"features":{}}`, `["type=volume,source=project,target=/cache"]`},
		{"empty", `{"mounts":["type=volume,source=project,target=/cache"]}`, `{"features":{},"mounts":[]}`, `["type=volume,source=project,target=/cache"]`},
		{"equivalent", `{"mounts":["type=bind,source=/synthetic,target=/data,readonly"]}`, `{"features":{},"mounts":["dst=/data,src=/synthetic,ro,type=bind"]}`, `["type=bind,source=/synthetic,target=/data,readonly"]`},
		{"nested", `{"mounts":["type=volume,source=project,target=/cache"]}`, `{"features":{},"mounts":[{"type":"volume","target":"/cache/nested"},"type=bind,source=/absent,target=/independent,readonly","type=volume,source=nested,target=/independent/nested"]}`, `["type=volume,source=project,target=/cache",{"type":"volume","target":"/cache/nested"},"type=bind,source=/absent,target=/independent,readonly","type=volume,source=nested,target=/independent/nested"]`},
		{"disabled workspace mount", `{"workspaceMount":""}`, `{"features":{},"mounts":["type=volume,source=data,target=/data"]}`, `["type=volume,source=data,target=/data"]`},
		{"native destination alias", `{}`, `{"features":{},"mounts":["type=volume,source=data,dest=/data"]}`, `["type=volume,source=data,dest=/data"]`},
		{"native option validation", `{}`, `{"features":{},"mounts":["type=bind,source=/absent,target=/data,readonly,ro,unknown-option"]}`, `["type=bind,source=/absent,target=/data,readonly,ro,unknown-option"]`},
		{"native source syntax", `{}`, `{"features":{},"mounts":["type=bind,source=/literal\"quote,target=/data,readonly"]}`, `["type=bind,source=/literal\"quote,target=/data,readonly"]`},
		{"native target variables", `{"workspaceFolder":"/project"}`, `{"features":{},"mounts":["type=volume,source=data,target=${containerWorkspaceFolder}/nested"]}`, `["type=volume,source=data,target=${containerWorkspaceFolder}/nested"]`},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			workspace, profile := t.TempDir(), t.TempDir()

			writeFile(t, filepath.Join(workspace, ".devcontainer.json"), scenario.project, 0600)
			writeFile(t, filepath.Join(profile, "devcontainer.json"), scenario.profile, 0600)
			definition, _, release, err := overlayprofiles.PrepareCommand(context.Background(), overlayprofiles.OverlayProfilesApplyRequest{
				WorkspaceFolder: workspace, OverlayProfileFolder: profile,
			}, io.Discard)
			defer release()

			if err != nil {
				t.Fatal(err)
			}

			data, err := os.ReadFile(definition.Config)

			if err != nil {
				t.Fatal(err)
			}

			var config map[string]any
			var want []any
			_ = json.Unmarshal(data, &config)
			_ = json.Unmarshal([]byte(scenario.want), &want)

			if !reflect.DeepEqual(config["mounts"], want) {
				t.Fatalf("mounts changed: %v want %v", config["mounts"], want)
			}
		})
	}
}

func TestOverlayProfileMountReuseDoesNotRestageOrRetrofit(t *testing.T) {
	bin, workspace, profile := t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv("PATH", bin)
	t.Setenv("TMPDIR", t.TempDir())
	t.Setenv("OVERLAY_PROFILE_TEST_EXISTING", "")
	t.Setenv("OVERLAY_PROFILE_TEST_AUTH", "")

	for _, tool := range []string{"podman", "devcontainer"} {
		data, err := os.ReadFile(filepath.Join("tests", "fixtures", "native-tools", tool))

		if err != nil {
			t.Fatal(err)
		}

		writeFile(t, filepath.Join(bin, tool), string(data), 0700)
	}

	writeFile(t, filepath.Join(workspace, ".devcontainer.json"), `{"image":"synthetic","workspaceFolder":"/project"}`, 0600)
	writeFile(t, filepath.Join(profile, "devcontainer.json"), `{"features":{},"mounts":["type=bind,source=/synthetic/old,target=/data,readonly"]}`, 0600)
	component := overlayprofiles.CreateNativeOverlayProfilesComponent(io.Discard)
	request := overlayprofiles.OverlayProfilesApplyRequest{WorkspaceFolder: workspace, OverlayProfileFolder: profile}
	environment, err := component.Apply(context.Background(), request)

	if err != nil {
		t.Fatal(err)
	}

	original, err := os.ReadFile(environment.EffectiveConfig)

	if err != nil {
		t.Fatal(err)
	}

	t.Setenv("OVERLAY_PROFILE_TEST_EXISTING", environment.EffectiveWorkspace)
	writeFile(t, filepath.Join(profile, "devcontainer.json"), `{"features":{},"mounts":["type=bind,source=/synthetic/new,target=/data,readonly"]}`, 0600)
	reused, err := component.Apply(context.Background(), request)

	if err != nil || !reused.Reused || reused.ContainerID != environment.ContainerID || reused.EffectiveConfig != environment.EffectiveConfig {
		t.Fatalf("mount change altered native reuse: %+v %v", reused, err)
	}

	data, err := os.ReadFile(reused.EffectiveConfig)

	if err != nil || string(data) != string(original) || strings.Contains(string(data), "/synthetic/new") {
		t.Fatalf("reuse retrofitted mounts: %s %v", data, err)
	}

	arguments := filepath.Join(t.TempDir(), "not-started")
	t.Setenv("OVERLAY_PROFILE_TEST_ARGUMENTS", arguments)
	writeFile(t, filepath.Join(profile, "devcontainer.json"), `{"features":{},"mounts":["type=bind,source=/synthetic/new,target=/project"]}`, 0600)
	_, err = component.Apply(context.Background(), request)

	if err == nil || !strings.Contains(err.Error(), "conflicts") {
		t.Fatalf("reuse bypassed mount validation: %v", err)
	}

	if _, err := os.Stat(arguments); !os.IsNotExist(err) {
		t.Fatalf("reused conflicting subject was started: %v", err)
	}
}
