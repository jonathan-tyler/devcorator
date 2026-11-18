package main_test

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func controlledEngine(t *testing.T, command *exec.Cmd) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "components", "profiles", "tests", "fixtures", "native-tools", "podman"))

	if err != nil {
		t.Fatal(err)
	}

	projectFile(t, strings.TrimPrefix(command.Env[0], "PATH="), "podman", string(data))

	if err := os.Chmod(filepath.Join(strings.TrimPrefix(command.Env[0], "PATH="), "podman"), 0700); err != nil {
		t.Fatal(err)
	}
}

func TestCollectionSelectionAndPortableTranslation(t *testing.T) {
	binary := forwardingBinary(t)

	for _, operation := range []string{"up", "build", "read-configuration"} {
		for _, location := range []string{"default", "relative", "absolute", "home fallback"} {
			t.Run(operation+"/"+location, func(t *testing.T) {
				command, observation := controlledCommand(t, binary, operation, "--portable", "--log-level=trace", "--remote-env", "VALUE=with spaces")
				controlledEngine(t, command)
				home := strings.TrimPrefix(command.Env[1], "HOME=")
				base := filepath.Join(home, "devcorator")
				collection := filepath.Join(base, "profiles")
				settings := "{/* untouched */}"

				switch location {
				case "relative":
					settings = `{"profilesDirectory":"other profiles",}`
					collection = filepath.Join(base, "other profiles")
				case "absolute":
					collection = t.TempDir()
					settings = fmt.Sprintf(`{"profilesDirectory":%q}`, collection)
				case "home fallback":
					command.Env = append(command.Env, "XDG_CONFIG_HOME=")
					base = filepath.Join(home, ".config", "devcorator")
					collection = filepath.Join(base, "profiles")
				}

				settingsPath := projectFile(t, base, "config.jsonc", settings)
				fragment := `{"name":"portable profile","image":"example.test/portable:1","features":{"example.test/features/proof:1":true}}`
				profilePath := projectFile(t, collection, "one profile/devcontainer.json", fragment)
				projectFile(t, command.Dir, ".devcontainer.json", `{"image":"must-not-select","postCreateCommand":"must-not-run"}`)
				var stdout, stderr bytes.Buffer
				command.Stdout, command.Stderr = &stdout, &stderr

				if err := command.Run(); err != nil {
					t.Fatalf("portable: %v %s", err, &stderr)
				}

				observed := observe(t, observation)

				if observed.Config["image"] != "example.test/portable:1" || observed.Config["postCreateCommand"] != nil || observed.Config["workspaceMount"] != "source="+command.Dir+",target=/workspaces/"+filepath.Base(command.Dir)+",type=bind" {
					t.Fatalf("portable mode/profile/workspace lost: %v", observed.Config)
				}

				if stdout.String() != "{\"outcome\":\"success\",\"containerId\":\"controlled-container\"}\n" || strings.Contains(strings.Join(observed.Args, "|"), "--portable") || !strings.Contains(strings.Join(observed.Args, "|"), "VALUE=with spaces") {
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

func TestProfileRejectionsHaveNoDependentEffects(t *testing.T) {
	binary := forwardingBinary(t)

	for _, operation := range []string{"up", "build", "read-configuration"} {
		for _, scenario := range []struct{ name, fragment, want string }{
			{"zero", "", "no eligible profiles"},
			{"all portable", `{"image":"example.test/base:1","features":{},"customizations":{"devcorator":{"portableOnly":true}}}`, "no eligible profiles"},
			{"explicit portable-only", `{"image":"example.test/base:1","features":{},"customizations":{"devcorator":{"portableOnly":true}}}`, "portable-only"},
			{"missing image", `{"features":{}}`, "requires a usable profile image"},
			{"multiple", `{"image":"example.test/base:1","features":{}}`, "multiple eligible profiles"},
		} {
			t.Run(operation+"/"+scenario.name, func(t *testing.T) {
				command, observation := controlledCommand(t, binary, operation, "--config", "./.devcontainer.json")
				projectFile(t, command.Dir, ".devcontainer.json", `{"image":"project-image"}`)
				temporary := t.TempDir()
				command.Env = append(command.Env, "TMPDIR="+temporary)
				home := strings.TrimPrefix(command.Env[1], "HOME=")
				collection := filepath.Join(home, "devcorator", "profiles")

				if scenario.fragment != "" {
					projectFile(t, collection, "one/devcontainer.json", scenario.fragment)
				}

				switch scenario.name {
				case "all portable":
					projectFile(t, collection, "two/devcontainer.json", scenario.fragment)
				case "explicit portable-only":
					command.Args = append(command.Args, "--profile", filepath.Join(collection, "one"))
				case "missing image":
					command.Args = []string{binary, operation, "--portable", "--profile", filepath.Join(collection, "one")}
				case "multiple":
					projectFile(t, collection, "two/devcontainer.json", scenario.fragment)
				}

				var stdout, stderr bytes.Buffer
				command.Stdout, command.Stderr = &stdout, &stderr

				if err := command.Run(); err == nil || !strings.Contains(stderr.String(), scenario.want) || stdout.Len() != 0 {
					t.Fatalf("rejection: %v stdout=%s stderr=%s", err, &stdout, &stderr)
				}

				if _, err := os.Stat(observation); !os.IsNotExist(err) {
					t.Fatal("rejection invoked native command")
				}

				if staged, err := os.ReadDir(temporary); err != nil || len(staged) != 0 {
					t.Fatalf("rejection staged state: %v %v", staged, err)
				}
			})
		}
	}
}

func TestPortableContradictionPrecedesTools(t *testing.T) {
	binary := forwardingBinary(t)

	for _, operation := range []string{"up", "build", "read-configuration"} {
		command := exec.Command(binary, operation, "--portable", "--config", "./somewhere")
		command.Env = []string{"PATH=/nonexistent", "HOME=" + t.TempDir()}
		output, err := command.CombinedOutput()
		exit, ok := err.(*exec.ExitError)

		if !ok || exit.ExitCode() != 2 || !strings.Contains(string(output), "contradicts") {
			t.Fatalf("contradictory mode: %v %s", err, output)
		}
	}
}

func TestTerminalModeBeforeProfileAndPortableChoice(t *testing.T) {
	binary := forwardingBinary(t)
	command, observation := controlledCommand(t, binary, "read-configuration")
	projectFile(t, command.Dir, ".devcontainer.json", `{"image":"project-must-not-win"}`)
	home := strings.TrimPrefix(command.Env[1], "HOME=")
	profile := projectFile(t, home, "devcorator/profiles/portable/devcontainer.json", `{"image":"portable-selected","features":{},"customizations":{"devcorator":{"portableOnly":true}}}`)
	var stdout bytes.Buffer
	command.Stdout = &stdout
	transcript, err := terminalSelection(t, command, "\x1b[B\r")

	if err != nil {
		t.Fatalf("portable choice: %v %q", err, transcript)
	}

	observed := observe(t, observation)

	if observed.Config["image"] != "portable-selected" || !strings.Contains(transcript, ". — portable") || !strings.Contains(transcript, filepath.Dir(profile)) || observed.Config["workspaceMount"] != "source="+command.Dir+",target=/workspaces/"+filepath.Base(command.Dir)+",type=bind" {
		t.Fatalf("mode chosen after profile filtering or wrong workspace: %v %q", observed.Config, transcript)
	}
}

func TestTerminalProfileIdentityAndCancellation(t *testing.T) {
	binary := forwardingBinary(t)

	for _, cancel := range []bool{false, true} {
		t.Run(fmt.Sprint(cancel), func(t *testing.T) {
			command, observation := controlledCommand(t, binary, "read-configuration", "--portable")
			temporary := t.TempDir()
			command.Env = append(command.Env, "TMPDIR="+temporary)
			home := strings.TrimPrefix(command.Env[1], "HOME=")
			first := projectFile(t, home, "devcorator/profiles/one profile/devcontainer.json", `{"name":"same name","image":"first-image","features":{}}`)
			second := projectFile(t, home, "devcorator/profiles/two profile/devcontainer.json", `{"name":"same name","image":"second-image","features":{}}`)
			var stdout bytes.Buffer
			command.Stdout = &stdout
			keys := "\x1b[B\r"

			if cancel {
				keys = "\x03"
			}

			transcript, err := terminalChoices(t, command, []terminalInput{{"Select profile", keys}})

			if cancel {
				if err == nil || stdout.Len() != 0 {
					t.Fatalf("cancel: %v %q", err, stdout.String())
				}

				if _, err := os.Stat(observation); !os.IsNotExist(err) {
					t.Fatal("profile cancellation launched")
				}
			} else {
				if err != nil || observe(t, observation).Config["image"] != "second-image" {
					t.Fatalf("opaque identity lost: %v %q", err, transcript)
				}
			}

			if !strings.Contains(transcript, filepath.Dir(first)) || !strings.Contains(transcript, filepath.Dir(second)) || !strings.Contains(transcript, "same name") {
				t.Fatalf("profile display lost identity: %q", transcript)
			}

			if entries, err := os.ReadDir(temporary); err != nil || len(entries) != 0 {
				t.Fatalf("picker retained staged state: %v %v", entries, err)
			}

			entries, err := os.ReadDir(filepath.Join(home, "devcorator"))

			if err != nil || len(entries) != 1 || entries[0].Name() != "profiles" {
				t.Fatalf("picker remembered choice/settings: %v %v", entries, err)
			}
		})
	}
}

func TestPortableLocalPayloadAndNativeOrdering(t *testing.T) {
	binary := forwardingBinary(t)

	for _, operation := range []string{"up", "build", "read-configuration"} {
		t.Run(operation, func(t *testing.T) {
			command, observation := controlledCommand(t, binary, operation, "--portable", "--profile", "./profile with spaces")
			controlledEngine(t, command)
			fragment := `{"image":"example.test/base:1","features":{"./features/tools":{},"./features/dotfiles":{}}}`
			profile := filepath.Join(command.Dir, "profile with spaces")
			sources := map[string]string{
				"devcontainer.json":                           fragment,
				"features/tools/devcontainer-feature.json":    `{"id":"tools-agent"}`,
				"features/dotfiles/devcontainer-feature.json": `{"id":"dotfiles-agent","installsAfter":["tools-agent"]}`,
				"features/dotfiles/home/marker":               "copied rendered payload\n",
			}

			for relative, contents := range sources {
				projectFile(t, profile, relative, contents)
			}

			if output, err := command.CombinedOutput(); err != nil {
				t.Fatalf("portable payload translation: %v %s", err, output)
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

			if !tools || !dotfiles {
				t.Fatalf("native Feature identities lost: %v", observed.Metadata)
			}

			for relative, expected := range sources {
				if data, err := os.ReadFile(filepath.Join(profile, relative)); err != nil || string(data) != expected {
					t.Fatalf("profile source changed: %s", relative)
				}
			}
		})
	}
}

func TestLaunchNativeStatusAndArguments(t *testing.T) {
	binary := forwardingBinary(t)

	for _, operation := range []string{"up", "build", "read-configuration"} {
		command, observation := controlledCommand(t, binary, operation, "--portable", "--profile", "./profile", "--native-option=space and 'quotes'")
		controlledEngine(t, command)
		projectFile(t, command.Dir, "profile/devcontainer.json", `{"image":"example.test/base:1","features":{}}`)
		command.Env = append(command.Env, "ENDPOINT_EXIT=37")
		var stdout, stderr bytes.Buffer
		command.Stdout, command.Stderr = &stdout, &stderr
		err := command.Run()
		exit, ok := err.(*exec.ExitError)

		if !ok || exit.ExitCode() != 37 || stdout.String() != "{\"outcome\":\"success\",\"containerId\":\"controlled-container\"}\n" || !strings.Contains(stderr.String(), "native diagnostics") || !strings.Contains(strings.Join(observe(t, observation).Args, "|"), "--native-option=space and 'quotes'") {
			t.Fatalf("native result changed: %v stdout=%q stderr=%q", err, stdout.String(), stderr.String())
		}
	}
}

func TestProjectCollectionEligibilityAndImagePrecedence(t *testing.T) {
	binary := forwardingBinary(t)

	for _, customization := range []string{"", `,"customizations":{"devcorator":{"portableOnly":false}}`} {
		command, observation := controlledCommand(t, binary, "read-configuration", "--config", "./.devcontainer.json")
		project := `{"image":"project-image","remoteUser":"developer","postCreateCommand":["./setup"]}`
		projectFile(t, command.Dir, ".devcontainer.json", project)
		home := strings.TrimPrefix(command.Env[1], "HOME=")
		projectFile(t, home, "devcorator/profiles/eligible/devcontainer.json", `{"image":"ignored-profile-image","features":{}`+customization+`}`)
		projectFile(t, home, "devcorator/profiles/portable/devcontainer.json", `{"image":"portable-image","features":{},"customizations":{"devcorator":{"portableOnly":true}}}`)

		if output, err := command.CombinedOutput(); err != nil {
			t.Fatalf("project collection eligibility: %v %s", err, output)
		}

		observed := observe(t, observation)

		if observed.Config["image"] != "project-image" || observed.Config["remoteUser"] != "developer" || len(observed.Config["postCreateCommand"].([]any)) != 1 {
			t.Fatalf("profile replaced project behavior: %v", observed.Config)
		}
	}
}

func TestSolePortableLaunchSelectsAutomatically(t *testing.T) {
	binary := forwardingBinary(t)
	command, observation := controlledCommand(t, binary, "read-configuration")
	home := strings.TrimPrefix(command.Env[1], "HOME=")
	projectFile(t, home, "devcorator/profiles/one/devcontainer.json", `{"image":"portable-image","features":{}}`)

	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("sole portable launch: %v %s", err, output)
	}

	if observed := observe(t, observation); observed.Config["image"] != "portable-image" {
		t.Fatalf("sole portable launch not selected: %v", observed.Config)
	}
}

func TestBothTerminalChoicesUseSelectedMode(t *testing.T) {
	binary := forwardingBinary(t)
	command, observation := controlledCommand(t, binary, "read-configuration")
	projectFile(t, command.Dir, ".devcontainer.json", `{"image":"project-selected"}`)
	home := strings.TrimPrefix(command.Env[1], "HOME=")
	projectFile(t, home, "devcorator/profiles/one/devcontainer.json", `{"name":"same name","features":{"example.test/features/first:1":{}}}`)
	projectFile(t, home, "devcorator/profiles/two/devcontainer.json", `{"name":"same name","features":{"example.test/features/second:1":{}}}`)
	projectFile(t, home, "devcorator/profiles/portable/devcontainer.json", `{"features":{},"customizations":{"devcorator":{"portableOnly":true}}}`)
	transcript, err := terminalChoices(t, command, []terminalInput{{"Select project configuration", "\r"}, {"Select profile", "\x1b[B\r"}})

	if err != nil {
		t.Fatalf("two-stage selection: %v %q", err, transcript)
	}

	observed := observe(t, observation)
	features := observed.Config["features"].(map[string]any)

	if observed.Config["image"] != "project-selected" || len(features) != 1 || features["example.test/features/second:1"] == nil || strings.Index(transcript, "Select project configuration") > strings.Index(transcript, "Select profile") {
		t.Fatalf("mode/eligibility/opaque profile handoff lost: %v %q", observed.Config, transcript)
	}
}
