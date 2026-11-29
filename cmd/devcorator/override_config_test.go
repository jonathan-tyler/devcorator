package main_test

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOverrideContentsKeepSourceRelativeInputsAndLockfile(t *testing.T) {
	binary := forwardingBinary(t)

	for _, operation := range []string{"up", "build", "read-configuration"} {
		t.Run(operation, func(t *testing.T) {
			command, observation, state := controlledUp(t, binary, "--overlay", "./profile")
			command.Args[1] = operation
			source := projectFile(t, command.Dir, ".devcontainer/named/devcontainer.json", `{"image":"source-image","features":{"example.test/features/shared:1":{"mode":"source"}}}`)
			override := projectFile(t, command.Dir, "other/override.json", `{"build":{"dockerfile":"Containerfile","context":"."},"features":{"./local":{},"example.test/features/shared:1":{"mode":"override"}}}`)
			projectFile(t, command.Dir, "profile/devcontainer.json", `{"features":{"example.test/features/shared:1":{"mode":"profile"}}}`)
			projectFile(t, command.Dir, ".devcontainer/named/local/devcontainer-feature.json", `{"id":"source-local"}`)
			projectFile(t, command.Dir, "other/local/devcontainer-feature.json", `{"id":"wrong-root"}`)
			projectFile(t, command.Dir, ".devcontainer/named/devcontainer-lock.json", `{"features":{},"origin":"source"}`)
			projectFile(t, command.Dir, "other/devcontainer-lock.json", `{"features":{},"origin":"wrong-root"}`)

			if err := os.WriteFile(state, []byte(`{}`), 0600); err != nil {
				t.Fatal(err)
			}

			command.Args = append(command.Args, "--config", source, "--override-config", override)
			var stdout, stderr bytes.Buffer
			command.Stdout, command.Stderr = &stdout, &stderr

			if err := command.Run(); err != nil {
				t.Fatalf("override %s: %v %s", operation, err, &stderr)
			}

			observed := observe(t, observation)
			build := observed.Config["build"].(map[string]any)
			root := filepath.Dir(source)

			if build["context"] != root || build["dockerfile"] != filepath.Join(root, "Containerfile") {
				t.Fatalf("override changed source-relative build inputs: %v", build)
			}

			local := ""

			for _, metadata := range observed.Metadata {
				local, _ = metadata["id"].(string)
			}

			features := observed.Config["features"].(map[string]any)
			options := features["example.test/features/shared:1"].(map[string]any)

			if local != "source-local" || options["mode"] != "override" || observed.Lock != `{"features":{},"origin":"source"}` {
				t.Fatalf("contents/source roots mixed: local=%q features=%v lock=%q", local, features, observed.Lock)
			}

			for path, want := range map[string]string{source: `{"image":"source-image","features":{"example.test/features/shared:1":{"mode":"source"}}}`, override: `{"build":{"dockerfile":"Containerfile","context":"."},"features":{"./local":{},"example.test/features/shared:1":{"mode":"override"}}}`, filepath.Join(root, "devcontainer-lock.json"): `{"features":{},"origin":"source"}`} {
				got, err := os.ReadFile(path)

				if err != nil || string(got) != want {
					t.Fatalf("source input changed: %s %v", path, err)
				}
			}
		})
	}
}

func TestOverrideOnlyUsesNativeDefaultSourceLocation(t *testing.T) {
	binary := forwardingBinary(t)

	for _, operation := range []string{"up", "build", "read-configuration"} {
		t.Run(operation, func(t *testing.T) {
			command, observation, state := controlledUp(t, binary, "--overlay", "./profile")
			command.Args[1] = operation

			if err := os.Remove(filepath.Join(command.Dir, ".devcontainer.json")); err != nil {
				t.Fatal(err)
			}

			override := projectFile(t, command.Dir, "other/override.json", `{"build":{"dockerfile":"Containerfile","context":"."},"features":{"./local":{}}}`)
			projectFile(t, command.Dir, ".devcontainer/local/devcontainer-feature.json", `{"id":"default-source-local"}`)
			projectFile(t, command.Dir, "other/local/devcontainer-feature.json", `{"id":"wrong-root"}`)

			if err := os.WriteFile(state, []byte(`{}`), 0600); err != nil {
				t.Fatal(err)
			}

			command.Args = append(command.Args, "--workspace-folder", command.Dir, "--override-config", override)
			var stderr bytes.Buffer
			command.Stderr = &stderr

			if err := command.Run(); err != nil {
				t.Fatalf("override-only %s: %v %s", operation, err, &stderr)
			}

			observed := observe(t, observation)
			root := filepath.Join(command.Dir, ".devcontainer")
			build := observed.Config["build"].(map[string]any)

			if build["context"] != root || build["dockerfile"] != filepath.Join(root, "Containerfile") {
				t.Fatalf("override-only changed native default source: %v", build)
			}

			for _, metadata := range observed.Metadata {
				if metadata["id"] != "default-source-local" {
					t.Fatalf("override-only local Feature root moved: %v", metadata)
				}
			}

			if len(observed.Metadata) != 1 {
				t.Fatalf("missing local Feature observation: %v", observed.Metadata)
			}

			if operation == "up" && !strings.Contains(strings.Join(observed.Args, "|"), "devcontainer.config_file="+filepath.Join(root, "devcontainer.json")) {
				t.Fatalf("override-only became an identity axis: %q", observed.Args)
			}
		})
	}
}
