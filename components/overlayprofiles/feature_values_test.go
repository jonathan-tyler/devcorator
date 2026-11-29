package overlayprofiles_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/jonathan-tyler/devcorator/components/overlayprofiles"
)

func TestPrepareCommandPreservesFeatureValues(t *testing.T) {
	values := `{"example.test/features/boolean:1":false,"example.test/features/string:1":"native string","example.test/features/object:1":{"nested":[null,9007199254740993]},"example.test/features/null:1":null,"example.test/features/number:1":1e400,"example.test/features/array:1":[false,"value",{"number":42}]}`

	for _, source := range []string{"profile", "additional", "profile with mounts"} {
		t.Run(source, func(t *testing.T) {
			workspace, profile, temporary := t.TempDir(), t.TempDir(), t.TempDir()

			t.Setenv("TMPDIR", temporary)

			fragment := `{"features":{}}`
			request := overlayprofiles.OverlayProfilesApplyRequest{WorkspaceFolder: workspace, OverlayProfileFolder: profile}

			if source != "additional" {
				fragment = `{"features":` + values + `}`
			} else {
				request.AdditionalInputs = []string{values}
			}

			if source == "profile with mounts" {
				fragment = `{"features":` + values + `,"mounts":["source=/synthetic,target=/data,type=bind,readonly"]}`
				request.AdditionalInputs = []string{values, values}
			}

			config := filepath.Join(workspace, ".devcontainer.json")
			profileConfig := filepath.Join(profile, "devcontainer.json")
			project := `{"image":"example.test/project:1"}`

			writeFile(t, config, project, 0600)
			writeFile(t, profileConfig, fragment, 0600)

			effective, additional, release, err := overlayprofiles.PrepareCommand(context.Background(), request, io.Discard)
			defer release()

			if err != nil {
				t.Fatal(err)
			}

			data, err := os.ReadFile(effective.Config)

			if err != nil {
				t.Fatal(err)
			}

			var object map[string]json.RawMessage

			if err := json.Unmarshal(data, &object); err != nil {
				t.Fatal(err)
			}

			if source == "profile with mounts" {
				var mounts bytes.Buffer

				if err := json.Compact(&mounts, object["mounts"]); err != nil {
					t.Fatal(err)
				}

				if mounts.String() != `["source=/synthetic,target=/data,type=bind,readonly"]` {
					t.Fatalf("mount declaration changed while composing raw values: %s", object["mounts"])
				}
			}

			for name, raw := range map[string]string{"effective": string(object["features"]), "additional": additional} {
				var got, want map[string]json.RawMessage

				if err := json.Unmarshal([]byte(raw), &got); err != nil {
					t.Fatal(err)
				}

				if err := json.Unmarshal([]byte(values), &want); err != nil {
					t.Fatal(err)
				}

				if len(got) != len(want) {
					t.Fatalf("%s references changed: %s", name, raw)
				}

				for reference, expected := range want {
					var compact bytes.Buffer

					if err := json.Compact(&compact, got[reference]); err != nil {
						t.Fatal(err)
					}

					if compact.String() != string(expected) {
						t.Fatalf("%s value for %s: got %s, want %s", name, reference, got[reference], expected)
					}
				}
			}

			for path, original := range map[string]string{config: project, profileConfig: fragment} {
				data, err := os.ReadFile(path)

				if err != nil || string(data) != original {
					t.Fatalf("source changed: %s: %s (%v)", path, data, err)
				}
			}

			release()

			entries, err := os.ReadDir(temporary)

			if err != nil || len(entries) != 0 {
				t.Fatalf("disposable state retained: %v (%v)", entries, err)
			}
		})
	}
}
