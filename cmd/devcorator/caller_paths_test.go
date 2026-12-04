package main_test

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func sourceTree(t *testing.T, root string) map[string]string {
	t.Helper()

	files := map[string]string{}
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkError error) error {
		if walkError != nil {
			return walkError
		}

		if entry.IsDir() {
			files[path] = "directory"
			return nil
		}

		data, err := os.ReadFile(path)

		files[path] = string(data)
		return err
	})

	if err != nil {
		t.Fatal(err)
	}

	return files
}

func TestCallerRelativeSelectorsKeepIndependentResourceBases(t *testing.T) {
	binary := forwardingBinary(t)

	for _, operation := range []string{"up", "build", "read-configuration"} {
		t.Run(operation, func(t *testing.T) {
			command, observation := controlledCommand(t, binary, operation,
				"--config", "./definitions with spaces/.devcontainer/named config/devcontainer.json",
				"--workspace-folder", "../project area/project workspace", "--overlay", "../overlay profile with spaces",
				"--remote-env", "UNCHANGED=value with spaces")

			installControlledEngine(t, command)

			root := command.Dir
			caller := filepath.Join(root, "unrelated caller")
			workspace := filepath.Join(root, "project area/project workspace")
			profile := filepath.Join(root, "overlay profile with spaces")
			configDirectory := filepath.Join(caller, "definitions with spaces/.devcontainer/named config")
			definition := `{"build":{"context":"../context with spaces","dockerfile":"Containerfile"},"features":{"./feature":{}},"workspaceFolder":"/inside/not-the-host","containerEnv":{"PROJECT":"${localWorkspaceFolder}"},"initializeCommand":["./prepare","argument with spaces"]}`
			config := projectFile(t, configDirectory, "devcontainer.json", definition)

			projectFile(t, configDirectory, "feature/devcontainer-feature.json", `{"id":"definition-resource"}`)
			projectFile(t, profile, "devcontainer.json", `{"features":{"./feature":{}}}`)
			projectFile(t, profile, "feature/devcontainer-feature.json", `{"id":"profile-resource"}`)
			projectFile(t, profile, "feature/home/marker", "profile-local bytes\n")

			for _, base := range []string{caller, workspace, configDirectory, profile} {
				projectFile(t, base, ".devcontainer.json", `{"image":"wrong-default"}`)

				if base != caller {
					projectFile(t, base, "definitions with spaces/.devcontainer/named config/devcontainer.json", `{"image":"wrong-config-base"}`)
				}

				if filepath.Join(base, "../overlay profile with spaces") != profile {
					projectFile(t, base, "../overlay profile with spaces/devcontainer.json", `{"features":{"wrong-profile-base":{}}}`)
				}

				if filepath.Join(base, "../project area/project workspace") != workspace {
					projectFile(t, base, "../project area/project workspace/.devcontainer.json", `{"image":"wrong-workspace-base"}`)
				}

				if base != configDirectory && base != profile {
					projectFile(t, base, "feature/devcontainer-feature.json", `{"id":"wrong-resource-base"}`)
				}
			}

			command.Dir = caller

			before := sourceTree(t, root)
			var stdout, stderr bytes.Buffer

			command.Stdout, command.Stderr = &stdout, &stderr

			if err := command.Run(); err != nil {
				t.Fatalf("caller-relative invocation: %v %s", err, &stderr)
			}

			observed := observe(t, observation)
			build := observed.Config["build"].(map[string]any)
			identities := map[any]bool{}
			payload := ""

			for reference, metadata := range observed.Metadata {
				identities[metadata["id"]] = true

				if metadata["id"] == "profile-resource" {
					payload = observed.Payloads[reference]
				}
			}

			if len(identities) != 2 || !identities["definition-resource"] || !identities["profile-resource"] || payload != "profile-local bytes\n" {
				t.Fatalf("configuration/profile resources used a competing base: %+v", observed)
			}

			if build["context"] != filepath.Join(configDirectory, "../context with spaces") || build["dockerfile"] != filepath.Join(configDirectory, "Containerfile") {
				t.Fatalf("configuration-local build paths lost: %v", build)
			}

			initialize := observed.Config["initializeCommand"].([]any)

			if !reflect.DeepEqual(initialize[4:], []any{workspace, "./prepare", "argument with spaces"}) || observed.Config["workspaceMount"] != "source="+workspace+",target=/inside/not-the-host,type=bind" || observed.Config["containerEnv"].(map[string]any)["PROJECT"] != workspace {
				t.Fatalf("caller/config/project/container workspaces confused: %+v", observed)
			}

			if operation == "up" && !strings.Contains(strings.Join(observed.Args, "|"), "devcontainer.config_file="+config) {
				t.Fatalf("original configuration identity lost: %v", observed.Args)
			}

			if stdout.String() != "{\"outcome\":\"success\",\"containerId\":\"controlled-container\"}\n" || !strings.Contains(strings.Join(observed.Args, "|"), "UNCHANGED=value with spaces") {
				t.Fatalf("structured stdout/forwarded value changed: %q %v", &stdout, observed.Args)
			}

			if after := sourceTree(t, root); !reflect.DeepEqual(before, after) {
				t.Fatalf("caller/project/definition/profile sources changed: before=%v after=%v", before, after)
			}

			t.Logf("caller=%q config=%q project=%q profile=%q container-workspace=%q consumer-cwd=%q", caller, config, workspace, profile, "/inside/not-the-host", observed.Cwd)
		})
	}
}

func mixedProjectSources(t *testing.T, root string) []string {
	t.Helper()

	paths := []string{
		"project one/.devcontainer/alpha config/devcontainer.json",
		"project one/.devcontainer/devcontainer.json",
		"project one/.devcontainer/zeta config/devcontainer.json",
		"project one/.devcontainer.json",
		"project two with spaces/.devcontainer.json",
	}

	for index, relative := range paths {
		paths[index] = projectFile(t, root, relative, fmt.Sprintf(`{"name":"same display name","image":"candidate-%d","workspaceFolder":"/inside/selected"}`, index))
	}

	return paths
}

func TestMixedLayoutTerminalPickerDispatchesExactOriginalIdentity(t *testing.T) {
	binary := forwardingBinary(t)

	for _, operation := range []string{"up", "build", "read-configuration"} {
		for selected := 0; selected < 5; selected++ {
			t.Run(fmt.Sprintf("%s/candidate-%d", operation, selected), func(t *testing.T) {
				command, observation := controlledCommand(t, binary, operation, "--pick", "--overlay", "./explicit overlay profile")

				installControlledEngine(t, command)

				paths := mixedProjectSources(t, command.Dir)

				projectFile(t, command.Dir, "explicit overlay profile/devcontainer.json", `{"features":{}}`)

				home := strings.TrimPrefix(command.Env[1], "HOME=")

				projectFile(t, home, "devcorator/overlay-profiles", "explicit overlay must bypass collection discovery")

				before := sourceTree(t, command.Dir)
				var stdout bytes.Buffer

				command.Stdout = &stdout

				transcript, err := terminalSelection(t, command, strings.Repeat("\x1b[B", selected)+"\r")

				if err != nil {
					t.Fatalf("mixed-layout selection: %v %q", err, transcript)
				}

				for _, path := range paths {
					if !strings.Contains(transcript, path) {
						t.Fatalf("picker omitted an eligible original identity %q: %q", path, transcript)
					}
				}

				workspace := filepath.Join(command.Dir, "project one")

				if selected == 4 {
					workspace = filepath.Join(command.Dir, "project two with spaces")
				}

				observed := observe(t, observation)

				if observed.Config["image"] != fmt.Sprintf("candidate-%d", selected) || observed.Config["workspaceMount"] != "source="+workspace+",target=/inside/selected,type=bind" {
					t.Fatalf("selected config/workspace replaced by default or duplicate name: %+v", observed)
				}

				if operation == "up" && (!strings.Contains(strings.Join(observed.Args, "|"), "devcontainer.config_file="+paths[selected]) || !strings.Contains(strings.Join(observed.Args, "|"), "devcontainer.local_folder="+workspace)) {
					t.Fatalf("original identity labels lost: %v", observed.Args)
				}

				if !strings.Contains(transcript, "workspace \""+workspace+"\"") || strings.Contains(transcript, "Select overlay profile") || stdout.String() != "{\"outcome\":\"success\",\"containerId\":\"controlled-container\"}\n" {
					t.Fatalf("presentation/bypass/structured stdout: %q stdout=%q", transcript, &stdout)
				}

				if !reflect.DeepEqual(before, sourceTree(t, command.Dir)) {
					t.Fatal("discovery/selection changed project sources")
				}

				t.Logf("selected original config=%q project=%q consumer-cwd=%q", paths[selected], workspace, observed.Cwd)
			})
		}
	}
}

func TestMixedLayoutPickerCancellationAndRejectionPreserveInputs(t *testing.T) {
	binary := forwardingBinary(t)

	for _, operation := range []string{"up", "build", "read-configuration"} {
		for _, phase := range []string{"nonterminal", "project", "profile"} {
			t.Run(operation+"/"+phase, func(t *testing.T) {
				command, observation := controlledCommand(t, binary, operation, "--pick")

				mixedProjectSources(t, command.Dir)

				endpoint, err := os.Executable()

				if err != nil {
					t.Fatal(err)
				}

				engine := filepath.Join(strings.TrimPrefix(command.Env[0], "PATH="), "engine")
				engineLog := filepath.Join(t.TempDir(), "engine.log")

				if err := os.Symlink(endpoint, engine); err != nil {
					t.Fatal(err)
				}

				command.Args = append(command.Args, "--docker-path", engine)
				command.Env = append(command.Env, "ENGINE_LOG="+engineLog)

				home := strings.TrimPrefix(command.Env[1], "HOME=")

				projectFile(t, home, "devcorator/config.jsonc", "{/* unchanged settings */}")
				projectFile(t, home, "devcorator/overlay-profiles/first/devcontainer.json", `{"features":{}}`)
				projectFile(t, home, "devcorator/overlay-profiles/second/devcontainer.json", `{"features":{}}`)

				temporary := t.TempDir()

				command.Env = append(command.Env, "TMPDIR="+temporary)

				before, settings := sourceTree(t, command.Dir), sourceTree(t, home)
				var stdout, stderr bytes.Buffer

				command.Stdout, command.Stderr = &stdout, &stderr

				transcript := ""

				if phase == "nonterminal" {
					err = command.Run()
					transcript = stderr.String()
				} else {
					inputs := []terminalInput{{"Select project configuration", "\x03"}}

					if phase == "profile" {
						inputs = []terminalInput{{"Select project configuration", "\r"}, {"Select overlay profile", "\x03"}}
					}

					transcript, err = terminalChoices(t, command, inputs)
				}

				expected := "selection cancelled"

				if phase == "nonterminal" {
					expected = "--pick requires stdin and stderr terminals"
				}

				if err == nil || !strings.Contains(transcript, expected) || stdout.Len() != 0 {
					t.Fatalf("wrong cancellation/rejection: %v stdout=%q terminal=%q", err, &stdout, transcript)
				}

				if _, err := os.Stat(observation); !os.IsNotExist(err) {
					t.Fatal("cancel/rejection invoked dependent native consumer")
				}

				if _, err := os.Stat(engineLog); !os.IsNotExist(err) {
					t.Fatal("cancel/rejection invoked dependent engine work")
				}

				if !reflect.DeepEqual(before, sourceTree(t, command.Dir)) || !reflect.DeepEqual(settings, sourceTree(t, home)) {
					t.Fatal("cancel/rejection changed sources/settings or remembered a choice")
				}

				if entries, err := os.ReadDir(temporary); err != nil || len(entries) != 0 {
					t.Fatalf("cancel/rejection staged dependent work: %v %v", entries, err)
				}
			})
		}
	}
}

func TestNonterminalMixedLayoutDefaultRemainsNativeOwned(t *testing.T) {
	binary := forwardingBinary(t)

	for _, operation := range []string{"up", "build", "read-configuration"} {
		for _, profile := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/profile=%v", operation, profile), func(t *testing.T) {
				command, observation := controlledCommand(t, binary, operation)

				installControlledEngine(t, command)
				command.Env = append(command.Env, "ENDPOINT_LOOKUP=1")
				mixedProjectSources(t, command.Dir)

				workspace := filepath.Join(command.Dir, "project one")

				command.Args = append(command.Args, "--workspace-folder", "./project one")

				home := strings.TrimPrefix(command.Env[1], "HOME=")

				projectFile(t, home, "devcorator/overlay-profiles", "ordinary lookup must not discover overlay profiles")

				if profile {
					command.Args = append(command.Args, "--overlay", "./explicit overlay profile")
					projectFile(t, command.Dir, "explicit overlay profile/devcontainer.json", `{"features":{}}`)
				}

				var stdout, stderr bytes.Buffer

				command.Stdout, command.Stderr = &stdout, &stderr

				if err := command.Run(); err != nil {
					t.Fatalf("ordinary nonterminal lookup: %v %s", err, &stderr)
				}

				observed := observe(t, observation)

				if observed.Config["image"] != "candidate-1" || strings.Contains(stderr.String(), "Select ") || strings.Contains(stderr.String(), "ignored project candidate") || stdout.String() != "{\"outcome\":\"success\",\"containerId\":\"controlled-container\"}\n" {
					t.Fatalf("ordinary native default/UI/streams changed: %+v stdout=%q stderr=%q", observed, &stdout, &stderr)
				}

				if !profile {
					for _, argument := range observed.Args {
						if argument == "--config" || argument == "--override-config" {
							t.Fatalf("ordinary lookup substituted explicit discovery: %v", observed.Args)
						}
					}
				}

				t.Logf("caller=%q project=%q default-config=%q controlled native baseline=0.91.0", command.Dir, workspace, filepath.Join(workspace, ".devcontainer/devcontainer.json"))
			})
		}
	}
}

func TestExplicitConfigurationBypassesOnlyProjectInteraction(t *testing.T) {
	binary := forwardingBinary(t)

	for _, explicitProfile := range []bool{false, true} {
		t.Run(fmt.Sprintf("explicit-profile=%v", explicitProfile), func(t *testing.T) {
			command, observation := controlledCommand(t, binary, "read-configuration", "--pick")
			paths := mixedProjectSources(t, command.Dir)

			command.Args = append(command.Args, "--config", paths[3])

			home := strings.TrimPrefix(command.Env[1], "HOME=")
			first := projectFile(t, home, "devcorator/overlay-profiles/first/devcontainer.json", `{"features":{"example.test/first:1":{}}}`)
			second := projectFile(t, home, "devcorator/overlay-profiles/second/devcontainer.json", `{"features":{"example.test/second:1":{}}}`)
			inputs := []terminalInput{{"Select overlay profile", "\x1b[B\r"}}

			feature := "example.test/second:1"

			if explicitProfile {
				command.Args = append(command.Args, "--overlay", filepath.Dir(first))
				inputs = nil
				feature = "example.test/first:1"
			}

			before, settings := sourceTree(t, command.Dir), sourceTree(t, home)
			var stdout bytes.Buffer

			command.Stdout = &stdout

			transcript, err := terminalChoices(t, command, inputs)

			if err != nil {
				t.Fatalf("explicit selector bypass: %v %q", err, transcript)
			}

			observed := observe(t, observation)

			if observed.Config["image"] != "candidate-3" || observed.Config["features"].(map[string]any)[feature] == nil || strings.Contains(transcript, "Select project configuration") {
				t.Fatalf("explicit selectors bypassed the wrong interaction: %+v %q", observed, transcript)
			}

			if explicitProfile && strings.Contains(transcript, "Select overlay profile") || !explicitProfile && (!strings.Contains(transcript, filepath.Dir(first)) || !strings.Contains(transcript, filepath.Dir(second))) {
				t.Fatalf("overlay profile interaction lost: %q", transcript)
			}

			if !reflect.DeepEqual(before, sourceTree(t, command.Dir)) || !reflect.DeepEqual(settings, sourceTree(t, home)) || stdout.String() != "{\"outcome\":\"success\",\"containerId\":\"controlled-container\"}\n" {
				t.Fatal("explicit selection changed sources/settings or polluted stdout")
			}
		})
	}
}
