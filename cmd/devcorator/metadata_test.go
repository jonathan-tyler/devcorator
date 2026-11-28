package main_test

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestOverlayProfileMetadataStagingBytes(t *testing.T) {
	binary := forwardingBinary(t)

	for _, operation := range []string{"up", "build", "read-configuration"} {
		for _, root := range []string{"project", "profile"} {
			for _, scenario := range []struct{ name, metadata, want string }{
				{"null", `{"future":true,"installsAfter":null}`, `{"future":true,"installsAfter":null}`},
				{"scalar", `{"installsAfter":"./support"}`, `{"installsAfter":"./support"}`},
				{"malformed", `{"installsAfter":`, `{"installsAfter":`},
				{"unselected", "{/* native */\"future\":42,\"installsAfter\":[null,\"./other\",],}\n", "{/* native */\"future\":42,\"installsAfter\":[null,\"./other\",],}\n"},
				{"selected", "{/* native */\"future\":{\"installsAfter\":[\"./support\"]},\"installsAfter\":[null, \"./supp\\u006frt\",42,\"example.test/features/remote:1\",\"./other\", \"./support\",],}\n", "{/* native */\"future\":{\"installsAfter\":[\"./support\"]},\"installsAfter\":[null, {{support}},42,\"example.test/features/remote:1\",\"./other\", {{support}},],}\n"},
				{"duplicate field", `{"installsAfter":["./other"],"installsAfter":["./support"]}`, `{"installsAfter":["./other"],"installsAfter":[{{support}}]}`},
			} {
				t.Run(operation+"/"+root+"/"+scenario.name, func(t *testing.T) {
					profile := t.TempDir()
					command, observation := controlledCommand(t, binary, operation, "--overlay", profile)
					bin := strings.TrimPrefix(command.Env[0], "PATH=")
					podman, err := os.ReadFile(filepath.Join("..", "..", "components", "overlayprofiles", "tests", "fixtures", "native-tools", "podman"))

					if err != nil {
						t.Fatal(err)
					}

					if err := os.WriteFile(filepath.Join(bin, "podman"), podman, 0700); err != nil {
						t.Fatal(err)
					}

					project := `{"image":"example.test/project:1","features":{}}`
					fragment := `{"features":{"./ordered":{},"./support":{}}}`
					folder := profile

					if root == "project" {
						project = `{"image":"example.test/project:1","features":{"./ordered":{},"./support":{}}}`
						fragment = `{"features":{}}`
						folder = command.Dir
					}

					sources := map[string]string{
						filepath.Join(command.Dir, ".devcontainer.json"):              project,
						filepath.Join(profile, "devcontainer.json"):                   fragment,
						filepath.Join(folder, "ordered", "devcontainer-feature.json"): scenario.metadata,
						filepath.Join(folder, "ordered", "resource.txt"):              "source-owned bytes",
						filepath.Join(folder, "support", "devcontainer-feature.json"): `{"id":"support"}`,
					}

					for path, data := range sources {
						if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
							t.Fatal(err)
						}

						if err := os.WriteFile(path, []byte(data), 0600); err != nil {
							t.Fatal(err)
						}
					}

					temporary := t.TempDir()
					command.Env = append(command.Env, "TMPDIR="+temporary, "ENDPOINT_EXIT=37")
					output, err := command.CombinedOutput()
					exit, ok := err.(*exec.ExitError)

					if !ok || exit.ExitCode() != 37 || !strings.Contains(string(output), "native diagnostics") {
						t.Fatalf("native status/diagnostics were not delegated: %v %s", err, output)
					}

					observed := observe(t, observation)
					var ordered, support string

					for reference := range observed.MetadataBytes {
						switch filepath.Base(reference) {
						case "ordered":
							ordered = reference
						case "support":
							support = reference
						}
					}

					replacement, _ := json.Marshal(support)
					want := strings.ReplaceAll(scenario.want, "{{support}}", string(replacement))

					if ordered == "" || support == "" || observed.MetadataBytes[ordered] != want {
						t.Fatalf("metadata rewrite/preservation: got %q want %q; selections %v", observed.MetadataBytes[ordered], want, observed.MetadataBytes)
					}

					for path, original := range sources {
						if data, err := os.ReadFile(path); err != nil || string(data) != original {
							t.Fatalf("source changed: %s: %q %v", path, data, err)
						}
					}

					// Up retains effective state when the engine reports a created subject, even on failure.
					if operation != "up" {
						entries, err := os.ReadDir(temporary)

						if err != nil || len(entries) != 0 {
							t.Fatalf("temporary command state not released: %v %v", entries, err)
						}
					}
				})
			}
		}
	}
}
