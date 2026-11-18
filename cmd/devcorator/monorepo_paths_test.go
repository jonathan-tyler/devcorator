package main_test

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestMonorepoChildBuildPreservesOriginalPathBases(t *testing.T) {
	binary := forwardingBinary(t)
	layouts := []struct {
		name, config, context, dockerfile, lock string
	}{
		{"flat", ".devcontainer.json", "..", "Containerfile", ".devcontainer-lock.json"},
		{"directory", ".devcontainer/devcontainer.json", "../..", "../Containerfile", ".devcontainer/devcontainer-lock.json"},
	}

	for _, layout := range layouts {
		for _, operation := range []string{"build", "read-configuration"} {
			t.Run(layout.name+"/"+operation, func(t *testing.T) {
				command, observation := controlledCommand(t, binary, operation)
				caller := command.Dir
				parent := filepath.Join(caller, "monorepo")
				child := filepath.Join(parent, "child")
				config := filepath.Join(child, layout.config)
				profile := filepath.Join(caller, "synthetic profile")
				definition := fmt.Sprintf(`{"build":{"context":%q,"dockerfile":%q},"workspaceFolder":"/work/child","containerEnv":{"PROJECT":"${localWorkspaceFolder}"},"features":{"./project-feature":{}}}`, layout.context, layout.dockerfile)
				sources := map[string]string{
					filepath.Join("monorepo/child", layout.config):                definition,
					filepath.Join("monorepo/child", layout.lock):                  `{"features":{}}`,
					"monorepo/child/Containerfile":                                "FROM scratch\nCOPY shared/payload /payload\n",
					"monorepo/shared/payload":                                     "intended parent input",
					"monorepo/Containerfile":                                      "parent-file decoy",
					"monorepo/child/.devcontainer/Containerfile":                  "config-directory-file decoy",
					"monorepo/child/shared/payload":                               "child-context decoy",
					"monorepo/child/.devcontainer/shared/payload":                 "config-context decoy",
					"Containerfile":                                               "caller-file decoy",
					"shared/payload":                                              "caller-context decoy",
					".devcontainer.json":                                          `{"image":"caller-config-decoy"}`,
					"synthetic profile/devcontainer.json":                         `{"features":{"./profile-feature":{}}}`,
					"synthetic profile/Containerfile":                             "profile-file decoy",
					"synthetic profile/shared/payload":                            "profile-context decoy",
					"synthetic profile/profile-feature/devcontainer-feature.json": `{"id":"selected-profile"}`,
					filepath.Join("monorepo/child", filepath.Dir(layout.config), "project-feature/devcontainer-feature.json"): `{"id":"selected-project"}`,
				}

				// The same relative Feature name exists at the wrong bases with different identities.
				for _, base := range []string{"", "monorepo", "synthetic profile"} {
					sources[filepath.Join(base, "project-feature/devcontainer-feature.json")] = `{"id":"project-decoy"}`
				}

				for relative, contents := range sources {
					projectFile(t, caller, relative, contents)
				}

				temporary := t.TempDir()

				command.Env = append(command.Env, "TMPDIR="+temporary)
				command.Args = append(command.Args,
					"--workspace-folder", "./monorepo/child",
					"--config", "./monorepo/child/"+layout.config,
					"--profile", "./synthetic profile", "--log-level=trace")

				if output, err := command.CombinedOutput(); err != nil {
					t.Fatalf("%s: %v %s", operation, err, output)
				}

				observed := observe(t, observation)
				build, ok := observed.Config["build"].(map[string]any)

				if !ok || build["context"] != parent || build["dockerfile"] != filepath.Join(child, "Containerfile") {
					t.Fatalf("original config %s must select parent context %s and child Containerfile, got %v", config, parent, build)
				}

				if observed.Cwd != caller || observed.Config["workspaceMount"] != "source="+child+",target=/work/child,type=bind" || observed.Config["containerEnv"].(map[string]any)["PROJECT"] != child {
					t.Fatalf("caller/project identity changed: cwd=%s config=%v", observed.Cwd, observed.Config)
				}

				// Check native options exactly; validate disposable paths and Feature references below.
				if len(observed.Args) != 12 {
					t.Fatalf("unexpected native arguments: %q", observed.Args)
				}

				effectiveWorkspace, effectiveConfig := observed.Args[6], observed.Args[8]
				expected := []string{operation, "--docker-path", "podman", "--docker-compose-path", "podman-compose", "--workspace-folder", effectiveWorkspace, "--config", effectiveConfig, "--log-level=trace"}

				if !reflect.DeepEqual(observed.Args[:10], expected) || observed.Args[10] != "--additional-features" || filepath.Dir(effectiveWorkspace) != temporary || effectiveConfig != filepath.Join(effectiveWorkspace, ".devcontainer/devcontainer.json") {
					t.Fatalf("native translation lost selected identities: %q", observed.Args)
				}

				ids := map[string]bool{}
				var profileReference string

				for reference, metadata := range observed.Metadata {
					ids[fmt.Sprint(metadata["id"])] = true

					if metadata["id"] == "selected-profile" {
						profileReference = reference
					}
				}

				if !reflect.DeepEqual(ids, map[string]bool{"selected-project": true, "selected-profile": true}) {
					t.Fatalf("original config/profile resources confused with decoys at %s or %s: %v", config, profile, ids)
				}

				var additional map[string]map[string]any

				if err := json.Unmarshal([]byte(observed.Args[11]), &additional); err != nil || !reflect.DeepEqual(additional, map[string]map[string]any{profileReference: {}}) {
					t.Fatalf("native profile Feature argument lost: %q (%v)", observed.Args[11], err)
				}

				actualSources := map[string]string{}
				err := filepath.WalkDir(caller, func(path string, entry fs.DirEntry, err error) error {
					if err != nil || entry.IsDir() {
						return err
					}

					data, err := os.ReadFile(path)

					if err != nil {
						return err
					}

					relative, err := filepath.Rel(caller, path)
					actualSources[relative] = string(data)
					return err
				})

				if err != nil || !reflect.DeepEqual(actualSources, sources) {
					t.Fatalf("source/config/profile/lockfile tree changed: %v\n got %v\nwant %v", err, actualSources, sources)
				}

				entries, err := os.ReadDir(temporary)

				if err != nil || len(entries) != 0 {
					t.Fatalf("effective state not released: %v %v", entries, err)
				}
			})
		}
	}
}
