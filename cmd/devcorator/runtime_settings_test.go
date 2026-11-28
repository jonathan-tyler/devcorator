package main_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestRuntimeSettingsPathsAndPrecedence(t *testing.T) {
	binary := forwardingBinary(t)

	for _, explicit := range []bool{false, true} {
		t.Run(map[bool]string{false: "configured", true: "explicit"}[explicit], func(t *testing.T) {
			args := []string{"build", "--image-name", "example.test/result:1"}

			if explicit {
				args = append(args, "--docker-path", "./caller tools/engine", "--docker-compose-path=./caller tools/compose")
			}

			command, path := controlledCommand(t, binary, args...)
			home := ""

			for _, variable := range command.Env {
				if strings.HasPrefix(variable, "HOME=") {
					home = strings.TrimPrefix(variable, "HOME=")
				}
			}

			settingsDirectory := filepath.Join(home, "devcorator")

			if err := os.Mkdir(settingsDirectory, 0700); err != nil {
				t.Fatal(err)
			}

			settings := `{"dockerPath":"./configured tools/engine","dockerComposePath":"compose-on-path","overlayProfilesDirectory":"../private profiles","authSecret":"not-for-build"}`
			config := filepath.Join(settingsDirectory, "config.jsonc")

			if err := os.WriteFile(config, []byte(settings), 0600); err != nil {
				t.Fatal(err)
			}

			projectFile(t, home, "private profiles/selected/devcontainer.json", `{"features":{}}`)

			if output, err := command.CombinedOutput(); err != nil {
				t.Fatalf("settings: %v %s", err, output)
			}

			engine := filepath.Join(settingsDirectory, "configured tools", "engine")
			compose := "compose-on-path"

			if explicit {
				engine = filepath.Join(command.Dir, "caller tools/engine")
				compose = filepath.Join(command.Dir, "caller tools/compose")
			}

			observed := observe(t, path)

			expected := []string{"build", "--docker-path", engine, "--docker-compose-path", compose, "--image-name", "example.test/result:1"}

			if explicit {
				expected = []string{"build", "--image-name", "example.test/result:1", "--docker-path", engine, "--docker-compose-path=" + compose}
			}

			if !slices.Equal(observed.Args, expected) || observed.Cwd != command.Dir {
				t.Fatalf("incorrect settings precedence/path bases: %+v", observed)
			}

			if data, err := os.ReadFile(config); err != nil || string(data) != settings {
				t.Fatal("settings mutated")
			}
		})
	}
}

func TestMalformedRuntimeSettingsRejectBeforeDelegation(t *testing.T) {
	binary := forwardingBinary(t)

	for _, key := range []string{"dockerPath", "dockerComposePath", "overlayProfilesDirectory"} {
		for _, value := range []any{"", " ", nil, 42, "bad\npath"} {
			command, path := controlledCommand(t, binary, "features", "info", "example.test/features/proof:1")
			home := strings.TrimPrefix(command.Env[1], "HOME=")
			folder := filepath.Join(home, "devcorator")

			if err := os.Mkdir(folder, 0700); err != nil {
				t.Fatal(err)
			}

			data, _ := json.Marshal(map[string]any{key: value})

			if err := os.WriteFile(filepath.Join(folder, "config.jsonc"), data, 0600); err != nil {
				t.Fatal(err)
			}

			output, err := command.CombinedOutput()

			if err == nil || !strings.Contains(string(output), key) {
				t.Fatalf("malformed %s accepted: %v %s", key, err, output)
			}

			if _, err := os.Stat(path); !os.IsNotExist(err) {
				t.Fatal("malformed settings delegated work")
			}
		}
	}
}
