package main_test

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func installControlledEngine(t *testing.T, command *exec.Cmd) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "components", "overlayprofiles", "tests", "fixtures", "native-tools", "podman"))

	if err != nil {
		t.Fatal(err)
	}

	bin := strings.TrimPrefix(command.Env[0], "PATH=")
	projectFile(t, bin, "podman", string(data))

	if err := os.Chmod(filepath.Join(bin, "podman"), 0700); err != nil {
		t.Fatal(err)
	}
}

func TestCollectionSelectionPathsAndNativeDefinition(t *testing.T) {
	binary := forwardingBinary(t)

	for _, operation := range []string{"up", "build", "read-configuration"} {
		for _, location := range []string{"default", "relative", "absolute", "home fallback"} {
			t.Run(operation+"/"+location, func(t *testing.T) {
				command, observation := controlledCommand(t, binary, operation, "--pick", "--config", "./.devcontainer.json", "--log-level=trace", "--remote-env", "VALUE=with spaces")
				installControlledEngine(t, command)
				home := strings.TrimPrefix(command.Env[1], "HOME=")
				base := filepath.Join(home, "devcorator")
				collection := filepath.Join(base, "overlay-profiles")
				settings := "{/* untouched */ \"profilesDirectory\": \"legacy\",}"

				switch location {
				case "relative":
					settings = `{"overlayProfilesDirectory":"other profiles",}`
					collection = filepath.Join(base, "other profiles")
				case "absolute":
					collection = t.TempDir()
					settings = fmt.Sprintf(`{"overlayProfilesDirectory":%q}`, collection)
				case "home fallback":
					command.Env = append(command.Env, "XDG_CONFIG_HOME=")
					base = filepath.Join(home, ".config", "devcorator")
					collection = filepath.Join(base, "overlay-profiles")
				}

				decoy := `{"features":{"example.test/features/decoy:1":true}}`
				projectFile(t, base, "profiles/decoy/devcontainer.json", decoy)
				projectFile(t, base, "legacy/decoy/devcontainer.json", decoy)
				projectFile(t, command.Dir, "other profiles/decoy/devcontainer.json", decoy)
				projectFile(t, command.Dir, "overlay-profiles/decoy/devcontainer.json", decoy)

				if collection != filepath.Join(base, "overlay-profiles") {
					projectFile(t, base, "overlay-profiles/decoy/devcontainer.json", decoy)
				}

				settingsPath := projectFile(t, base, "config.jsonc", settings)
				fragment := `{"name":"Feature customization","features":{"example.test/features/proof:1":true},"mounts":["type=bind,source=${localWorkspaceFolder}/data,target=/profile-data,readonly"]}`
				profilePath := projectFile(t, collection, "one profile/devcontainer.json", fragment)
				projectFile(t, command.Dir, ".devcontainer.json", `{"image":"selected-native-image","remoteUser":"developer","postCreateCommand":"./setup"}`)

				var stdout bytes.Buffer
				command.Stdout = &stdout
				transcript, err := terminalChoices(t, command, nil)

				if err != nil || !strings.Contains(transcript, filepath.Dir(profilePath)) {
					t.Fatalf("customization: %v %s", err, transcript)
				}

				observed := observe(t, observation)

				if observed.Config["image"] != "selected-native-image" || observed.Config["remoteUser"] != "developer" || observed.Config["postCreateCommand"] != "./setup" || observed.Config["workspaceMount"] != "source="+command.Dir+",target=/workspaces/"+filepath.Base(command.Dir)+",type=bind" {
					t.Fatalf("ordinary definition/workspace lost: %v", observed.Config)
				}

				mounts, ok := observed.Config["mounts"].([]any)

				if !ok || len(mounts) != 1 || mounts[0] != "type=bind,source="+command.Dir+"/data,target=/profile-data,readonly" {
					t.Fatalf("selected profile mounts/workspace lost: %v", observed.Config["mounts"])
				}

				remoteEnv := slices.Index(observed.Args, "--remote-env")

				if stdout.String() != "{\"outcome\":\"success\",\"containerId\":\"controlled-container\"}\n" ||
					slices.Contains(observed.Args, "--pick") || !slices.Contains(observed.Args, "--log-level=trace") ||
					remoteEnv < 0 || remoteEnv+1 >= len(observed.Args) || observed.Args[remoteEnv+1] != "VALUE=with spaces" {
					t.Fatalf("native streams/arguments: %q %q", stdout.String(), observed.Args)
				}

				for path, expected := range map[string]string{settingsPath: settings, profilePath: fragment} {
					if data, err := os.ReadFile(path); err != nil || string(data) != expected {
						t.Fatalf("input changed: %s", path)
					}
				}
			})
		}
	}
}

func TestOverlayProfileRejectionsHaveNoDependentEffects(t *testing.T) {
	binary := forwardingBinary(t)

	for _, operation := range []string{"up", "build", "read-configuration"} {
		for _, fragment := range []string{`{"features":null}`, `{"name":"missing features"}`, `{"features":{},"unexpected":true}`} {
			command, observation := controlledCommand(t, binary, operation, "--config", "./.devcontainer.json", "--overlay", "./profile")
			projectFile(t, command.Dir, ".devcontainer.json", `{"image":"project-image"}`)
			projectFile(t, command.Dir, "profile/devcontainer.json", fragment)
			temporary := t.TempDir()
			command.Env = append(command.Env, "TMPDIR="+temporary)
			var stdout, stderr bytes.Buffer
			command.Stdout, command.Stderr = &stdout, &stderr

			if err := command.Run(); err == nil || !strings.Contains(stderr.String(), "overlay profile") || stdout.Len() != 0 {
				t.Fatalf("rejection: %v stdout=%s stderr=%s", err, &stdout, &stderr)
			}

			if _, err := os.Stat(observation); !os.IsNotExist(err) {
				t.Fatal("rejection invoked native command")
			}

			if staged, err := os.ReadDir(temporary); err != nil || len(staged) != 0 {
				t.Fatalf("rejection staged state: %v %v", staged, err)
			}
		}
	}
}

func TestPickRequiresTerminalsBeforeDependentWork(t *testing.T) {
	binary := forwardingBinary(t)

	for _, operation := range []string{"up", "build", "read-configuration"} {
		command := exec.Command(binary, operation, "--pick", "--config", "./missing", "--overlay", "./missing")
		command.Env = []string{"PATH=/nonexistent", "HOME=" + t.TempDir()}
		output, err := command.CombinedOutput()

		if err == nil || !strings.Contains(string(output), "--pick requires stdin and stderr terminals") {
			t.Fatalf("terminal preflight: %v %s", err, output)
		}
	}
}

func TestTerminalOverlayProfileIdentityAndCancellation(t *testing.T) {
	binary := forwardingBinary(t)

	for _, cancel := range []bool{false, true} {
		t.Run(fmt.Sprint(cancel), func(t *testing.T) {
			command, observation := controlledCommand(t, binary, "read-configuration", "--pick", "--config", "./.devcontainer.json")
			projectFile(t, command.Dir, ".devcontainer.json", `{"image":"native-image"}`)
			temporary := t.TempDir()
			command.Env = append(command.Env, "TMPDIR="+temporary)
			home := strings.TrimPrefix(command.Env[1], "HOME=")
			first := projectFile(t, home, "devcorator/overlay-profiles/one profile/devcontainer.json", `{"name":"same name","features":{"example.test/features/first:1":{}}}`)
			second := projectFile(t, home, "devcorator/overlay-profiles/two profile/devcontainer.json", `{"name":"same name","features":{"example.test/features/second:1":{}}}`)
			var stdout bytes.Buffer
			command.Stdout = &stdout
			keys := "\x1b[B\r"

			if cancel {
				keys = "\x03"
			}

			transcript, err := terminalChoices(t, command, []terminalInput{{"Select overlay profile", keys}})

			if cancel {
				if err == nil || stdout.Len() != 0 {
					t.Fatalf("cancel: %v %q", err, stdout.String())
				}

				if _, err := os.Stat(observation); !os.IsNotExist(err) {
					t.Fatal("profile cancellation launched")
				}
			} else if err != nil || observe(t, observation).Config["features"].(map[string]any)["example.test/features/second:1"] == nil {
				t.Fatalf("opaque identity lost: %v %q", err, transcript)
			}

			if !strings.Contains(transcript, filepath.Dir(first)) || !strings.Contains(transcript, filepath.Dir(second)) || !strings.Contains(transcript, "same name") {
				t.Fatalf("profile display lost identity: %q", transcript)
			}

			if entries, err := os.ReadDir(temporary); err != nil || len(entries) != 0 {
				t.Fatalf("picker retained staged state: %v %v", entries, err)
			}

			entries, err := os.ReadDir(filepath.Join(home, "devcorator"))

			if err != nil || len(entries) != 1 || entries[0].Name() != "overlay-profiles" {
				t.Fatalf("picker remembered choice/settings: %v %v", entries, err)
			}
		})
	}
}

func TestOverlayProfileLocalPayloadAndNativeOrdering(t *testing.T) {
	binary := forwardingBinary(t)

	for _, operation := range []string{"up", "build", "read-configuration"} {
		t.Run(operation, func(t *testing.T) {
			command, observation := controlledCommand(t, binary, operation, "--overlay", "./profile with spaces")
			installControlledEngine(t, command)
			projectFile(t, command.Dir, ".devcontainer.json", `{"image":"ordinary-image"}`)
			profile := filepath.Join(command.Dir, "profile with spaces")
			sources := map[string]string{
				"devcontainer.json":                           `{"features":{"./features/tools":{},"./features/dotfiles":{}}}`,
				"features/tools/devcontainer-feature.json":    `{"id":"tools-agent"}`,
				"features/dotfiles/devcontainer-feature.json": `{"id":"dotfiles-agent","installsAfter":["tools-agent"]}`,
				"features/dotfiles/home/marker":               "copied rendered payload\n",
			}

			for relative, contents := range sources {
				projectFile(t, profile, relative, contents)
			}

			if output, err := command.CombinedOutput(); err != nil {
				t.Fatalf("payload translation: %v %s", err, output)
			}

			observed := observe(t, observation)
			tools, dotfiles := false, false

			for reference, metadata := range observed.Metadata {
				switch metadata["id"] {
				case "tools-agent":
					tools = true
				case "dotfiles-agent":
					dotfiles = true
					ordering, ok := metadata["installsAfter"].([]any)

					if !ok || len(ordering) != 1 || ordering[0] != "tools-agent" || observed.Payloads[reference] != "copied rendered payload\n" {
						t.Fatalf("native identity/order/payload lost: %v %v", metadata, observed.Payloads)
					}
				}
			}

			if !tools || !dotfiles || observed.Config["image"] != "ordinary-image" {
				t.Fatalf("native definition/Feature identities lost: %v", observed)
			}

			for relative, expected := range sources {
				if data, err := os.ReadFile(filepath.Join(profile, relative)); err != nil || string(data) != expected {
					t.Fatalf("profile source changed: %s", relative)
				}
			}
		})
	}
}

func TestBothTerminalChoicesResolveConfigBeforeOverlayProfile(t *testing.T) {
	binary := forwardingBinary(t)
	command, observation := controlledCommand(t, binary, "read-configuration", "--pick")
	projectFile(t, command.Dir, "first/.devcontainer.json", `{"image":"first-image"}`)
	projectFile(t, command.Dir, "second/.devcontainer.json", `{"image":"second-image"}`)
	home := strings.TrimPrefix(command.Env[1], "HOME=")
	projectFile(t, home, "devcorator/overlay-profiles/one/devcontainer.json", `{"name":"same name","features":{"example.test/features/first:1":{}}}`)
	projectFile(t, home, "devcorator/overlay-profiles/two/devcontainer.json", `{"name":"same name","features":{"example.test/features/second:1":{}}}`)
	transcript, err := terminalChoices(t, command, []terminalInput{{"Select project configuration", "\x1b[B\r"}, {"Select overlay profile", "\x1b[B\r"}})

	if err != nil {
		t.Fatalf("two-stage selection: %v %q", err, transcript)
	}

	observed := observe(t, observation)
	features := observed.Config["features"].(map[string]any)

	if observed.Config["image"] != "second-image" || len(features) != 1 || features["example.test/features/second:1"] == nil || strings.Index(transcript, "Select project configuration") > strings.Index(transcript, "Select overlay profile") {
		t.Fatalf("config/profile handoff lost: %v %q", observed.Config, transcript)
	}
}

func TestPickEmptyCandidatesAndExplicitBypass(t *testing.T) {
	binary := forwardingBinary(t)

	for _, scenario := range []string{"no configurations", "no overlay profiles", "explicit selectors"} {
		t.Run(scenario, func(t *testing.T) {
			command, observation := controlledCommand(t, binary, "read-configuration", "--pick")

			if scenario != "no configurations" {
				projectFile(t, command.Dir, ".devcontainer.json", `{"image":"ordinary-image"}`)
			}

			const explicitOption = "--overlay=./explicit overlay profile"

			if scenario == "explicit selectors" {
				home := strings.TrimPrefix(command.Env[1], "HOME=")
				projectFile(t, home, "devcorator/config.jsonc", `{"overlayProfilesDirectory":"bad-collection"}`)
				projectFile(t, home, "devcorator/bad-collection", "not a directory")
				projectFile(t, command.Dir, "nested/.devcontainer.json", `{"image":"unselected-image"}`)
				projectFile(t, command.Dir, "explicit overlay profile/devcontainer.json", `{"features":{"example.test/features/explicit:1":true}}`)
				command.Args = append(command.Args, "--config", "./.devcontainer.json", explicitOption)
			}

			transcript, err := terminalChoices(t, command, nil)

			if scenario == "explicit selectors" {
				if err != nil || strings.Contains(transcript, "Select overlay profile") || strings.Contains(transcript, "Select project configuration") {
					t.Fatalf("explicit selectors prompted: %v %q", err, transcript)
				}

				got := observe(t, observation)

				if got.Config["image"] != "ordinary-image" || string(got.Features["example.test/features/explicit:1"]) != "true" ||
					slices.Contains(got.Args, "--pick") || slices.Contains(got.Args, explicitOption) {
					t.Fatalf("explicit selectors did not select and strip options: %v", got)
				}
			} else {
				if err == nil || !strings.Contains(transcript, "no eligible") {
					t.Fatalf("empty collection: %v %q", err, transcript)
				}

				if _, err := os.Stat(observation); !os.IsNotExist(err) {
					t.Fatal("empty selection launched")
				}
			}
		})
	}
}
