package main_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestOverlayProfileMountsReachNativeOperationsWithoutChangingBases(t *testing.T) {
	binary := forwardingBinary(t)

	for _, operation := range []string{"up", "build", "read-configuration"} {
		t.Run(operation, func(t *testing.T) {
			command, observation, state := controlledUp(t, binary)
			command.Args[1] = operation
			command.Args = append(command.Args, "--workspace-folder", "./selected", "--config", "./selected/.devcontainer/named/devcontainer.json", "--override-config", "./override.json", "--overlay", "./profile", "--additional-features", `{"example.test/features/selected:1":{"profile":true}}`, "--native-option=preserved value", "--", "opaque", "--profile", "untouched", "--overlay", "", "with spaces")
			workspace := filepath.Join(command.Dir, "selected")
			config := projectFile(t, command.Dir, "selected/.devcontainer/named/devcontainer.json", `{"image":"source-identity"}`)
			project := `{"build":{"context":"../..","dockerfile":"../../Containerfile"},"remoteUser":"nonroot","containerEnv":{"KEEP":"facility"},"postStartCommand":"preserve-hook","workspaceFolder":"/project","workspaceMount":"source=${localWorkspaceFolder},target=/project,type=bind","mounts":["source=project-cache,target=/cache,type=volume","source=/synthetic/socket,target=/run/service.sock,type=bind,readonly"],"features":{"example.test/features/selected:1":{"project":true}}}`
			profile := `{"name":"synthetic","features":{"example.test/features/selected:1":{"profile":true}},"mounts":["source=/synthetic/absent,target=/absolute,type=bind,readonly,bind-propagation=rprivate","source=${localWorkspaceFolder}/data,target=/workspace-data,type=bind,readonly","source=${localEnv:MOUNT_SOURCE},target=/environment,type=bind,readonly","source=../caller-data,target=/relative,type=bind,readonly",{"type":"volume","source":"cache-name","target":"/volume"},{"type":"bind","source":"./native-object-source","target":"/object"},"source=rw-data,target=/writable,type=volume","source=nested-data,target=/project/nested,type=volume"]}`
			protected := map[string]string{
				config: projectFileContents(t, config),
				projectFile(t, command.Dir, "override.json", project):                                                 project,
				projectFile(t, command.Dir, "profile/devcontainer.json", profile):                                     profile,
				projectFile(t, command.Dir, "selected/.devcontainer/named/devcontainer-lock.json", `{"features":{}}`): `{"features":{}}`,
				projectFile(t, command.Dir, "unrelated-settings.json", `{"preserve":"bytes"}`):                        `{"preserve":"bytes"}`,
			}

			data, _ := json.Marshal(engineScenario{})

			if err := os.WriteFile(state, data, 0600); err != nil {
				t.Fatal(err)
			}

			command.Env = append(command.Env, "MOUNT_SOURCE=/synthetic/environment")
			output, err := command.CombinedOutput()

			if err != nil {
				t.Fatalf("%s: %v %s", operation, err, output)
			}

			observed := observe(t, observation)
			mounts := []any{
				"source=project-cache,target=/cache,type=volume",
				"source=/synthetic/socket,target=/run/service.sock,type=bind,readonly",
				"source=/synthetic/absent,target=/absolute,type=bind,readonly,bind-propagation=rprivate",
				"source=" + workspace + "/data,target=/workspace-data,type=bind,readonly",
				"source=${localEnv:MOUNT_SOURCE},target=/environment,type=bind,readonly",
				"source=../caller-data,target=/relative,type=bind,readonly",
				map[string]any{"type": "volume", "source": "cache-name", "target": "/volume"},
				map[string]any{"type": "bind", "source": "./native-object-source", "target": "/object"},
				"source=rw-data,target=/writable,type=volume",
				"source=nested-data,target=/project/nested,type=volume",
			}

			if !reflect.DeepEqual(observed.Config["mounts"], mounts) || observed.Cwd != command.Dir {
				t.Fatalf("native mount text/options or invocation cwd changed: %+v", observed)
			}

			build := observed.Config["build"].(map[string]any)

			if build["context"] != workspace || build["dockerfile"] != filepath.Join(workspace, "Containerfile") || observed.Lock != `{"features":{}}` {
				t.Fatalf("source config build/lock bases changed: %+v", observed)
			}

			if observed.Config["remoteUser"] != "nonroot" || observed.Config["postStartCommand"] != "preserve-hook" || !reflect.DeepEqual(observed.Config["containerEnv"], map[string]any{"KEEP": "facility"}) || observed.Config["workspaceMount"] != "source="+workspace+",target=/project,type=bind" {
				t.Fatalf("project facilities changed: %v", observed.Config)
			}

			features := observed.Config["features"].(map[string]any)

			if !reflect.DeepEqual(features["example.test/features/selected:1"], map[string]any{"project": true}) || !strings.Contains(string(output), "project options win") {
				t.Fatalf("additional Feature precedence/warning changed: %v %s", features, output)
			}

			argv := strings.Join(observed.Args, "|")

			if !strings.Contains(argv, "--native-option=preserved value") || !strings.HasSuffix(argv, "--|opaque|--profile|untouched|--overlay||with spaces") || (operation == "up" && !strings.Contains(argv, "devcontainer.config_file="+config)) {
				t.Fatalf("native argv or original identity lost: %q", observed.Args)
			}

			for path, original := range protected {
				if got := projectFileContents(t, path); got != original {
					t.Fatalf("protected source changed: %s", path)
				}
			}
		})
	}
}

func projectFileContents(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)

	if err != nil {
		t.Fatal(err)
	}

	return string(data)
}

func TestOverlayProfileMountConflictsRejectBeforeNativeMutation(t *testing.T) {
	binary := forwardingBinary(t)

	for _, operation := range []string{"up", "build", "read-configuration"} {
		for _, scenario := range []struct{ name, project, mounts string }{
			{"different source", `{"mounts":["source=/project,target=/data,type=bind,readonly"]}`, `["source=/other-sensitive,target=/data,type=bind,readonly"]`},
			{"weakened access", `{"mounts":["source=/project,target=/data,type=bind,readonly"]}`, `["source=/project,target=/data,type=bind"]`},
			{"profile options", `{}`, `["source=/synthetic,target=/data,type=bind,readonly","source=/synthetic,target=/data,type=bind"]`},
			{"workspace", `{"workspaceMount":"source=/project,target=/project,type=bind"}`, `["source=/synthetic,target=/project,type=bind"]`},
			{"workspace ancestor", `{"workspaceMount":"source=/project,target=/projects/selected,type=bind"}`, `["source=/synthetic,target=/projects,type=bind"]`},
			{"socket", `{"mounts":["source=/synthetic/socket,target=/run/service.sock,type=bind,readonly"]}`, `["source=/synthetic,target=/run,type=bind"]`},
			{"root", `{}`, `["source=/synthetic,target=/,type=bind"]`},
			{"target normalization", `{"mounts":["source=/project,target=/data,type=bind"]}`, `["source=/synthetic,target=/other/../data/,type=bind"]`},
			{"environment target", `{"mounts":["source=/project,target=/data,type=bind"]}`, `["source=/synthetic,target=${localEnv:TARGET:/data},type=bind"]`},
			{"native destination alias", `{"mounts":["source=/project,dest=/data,type=bind"]}`, `["source=/synthetic,target=/data,type=bind"]`},
			{"native environment alias", `{"mounts":["source=/project,target=/data,type=bind"]}`, `["source=/synthetic,target=${env:TARGET:/data},type=bind"]`},
			{"native workspace target", `{"workspaceFolder":"/project","workspaceMount":"source=/project,target=/project,type=bind"}`, `["source=/synthetic,target=${containerWorkspaceFolder},type=bind"]`},
			{"repeated options preserved", `{"mounts":["source=/project,target=/data,type=bind,readonly"]}`, `["source=/project,target=/data,type=bind,readonly,ro=false"]`},
			{"runArgs mount", `{"runArgs":["--mount=source=/synthetic/socket,target=/run/service.sock,type=bind,readonly"]}`, `["source=/synthetic,target=/run,type=bind"]`},
			{"runArgs volume", `{"runArgs":["-v","/synthetic/socket:/run/service.sock:ro"]}`, `["source=/synthetic,target=/run,type=bind"]`},
			{"runArgs short volume", `{"runArgs":["-v/synthetic/socket:/run/service.sock:ro"]}`, `["source=/synthetic,target=/run,type=bind"]`},
		} {
			t.Run(operation+"/"+scenario.name, func(t *testing.T) {
				command, observation, state := controlledUp(t, binary, "--overlay", "./profile", "--remove-existing-container")
				command.Args[1] = operation
				projectContents := `{"image":"synthetic",` + strings.TrimPrefix(scenario.project, "{")
				project := projectFile(t, command.Dir, ".devcontainer.json", projectContents)
				profile := projectFile(t, command.Dir, "profile/devcontainer.json", `{"features":{},"mounts":`+scenario.mounts+`}`)
				container := nativeState("controlled-container", command.Dir, project, "exited")
				data, _ := json.Marshal(engineScenario{Before: []engineContainer{container}, After: []engineContainer{container}})

				if err := os.WriteFile(state, data, 0600); err != nil {
					t.Fatal(err)
				}

				originalProfile := projectFileContents(t, profile)
				output, err := command.CombinedOutput()

				if err == nil || (!strings.Contains(string(output), "conflicts") && !strings.Contains(string(output), "covers")) || strings.Contains(string(output), "other-sensitive") {
					t.Fatalf("expected redacted actionable conflict before delegation: %v %s", err, output)
				}

				if _, err := os.Stat(observation); !os.IsNotExist(err) {
					t.Fatalf("native operation ran on conflicting mounts: %v", err)
				}

				if projectFileContents(t, project) != projectContents || projectFileContents(t, profile) != originalProfile {
					t.Fatal("conflict changed source bytes")
				}

				log, _ := os.ReadFile(state + ".log")

				if strings.Contains(string(log), "rm|") || strings.Contains(string(log), "start|") || strings.Contains(string(log), "run|") {
					t.Fatalf("conflict caused engine mutation: %s", log)
				}
			})
		}
	}
}

func TestOverlayProfileMountsProtectNativeAdditionalMounts(t *testing.T) {
	binary := forwardingBinary(t)

	for _, operation := range []string{"up", "build", "read-configuration"} {
		t.Run(operation, func(t *testing.T) {
			command, observation, _ := controlledUp(t, binary, "--overlay", "./profile", "--mount", "type=bind,source=/synthetic/socket,target=/run/service.sock,readonly")
			command.Args[1] = operation

			projectFile(t, command.Dir, "profile/devcontainer.json", `{"features":{},"mounts":["type=bind,source=/synthetic,target=/run,readonly"]}`)
			output, err := command.CombinedOutput()

			if err == nil || !strings.Contains(string(output), "covers") {
				t.Fatalf("native additional mount was not protected: %v %s", err, output)
			}

			if _, err := os.Stat(observation); !os.IsNotExist(err) {
				t.Fatalf("conflict delegated to native operation: %v", err)
			}
		})
	}
}
