package main_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const (
	excludedMarker = "excluded context marker"
	outsideMarker  = "above context marker"
)

type buildFile struct {
	Mode fs.FileMode
	Data string
}

type buildCall struct {
	processObservation
	Context    map[string]string
	Recipe     string
	Staging    map[string]buildFile
	WroteState bool
}

func recordBuildCall(log string, observed processObservation) (resultErr error) {
	call := buildCall{processObservation: observed, Context: map[string]string{}}
	file, err := os.OpenFile(log, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0600)

	if err != nil {
		return err
	}

	// Record the invocation even if inspecting its inputs or writing state fails.
	defer func() {
		resultErr = errors.Join(resultErr, json.NewEncoder(file).Encode(call), file.Close())
	}()

	build, _ := observed.Config["build"].(map[string]any)
	context, _ := build["context"].(string)

	if context != "" {
		for _, name := range []string{".containerignore", ".dockerignore", "shared/payload"} {
			data, err := os.ReadFile(filepath.Join(context, name))

			if err == nil {
				call.Context[name] = string(data)
			}
		}
	}

	if recipe, ok := build["dockerfile"].(string); ok {
		data, err := os.ReadFile(recipe)

		if err != nil {
			return err
		}

		call.Recipe = string(data)
	}

	call.Staging, err = snapshotBuildTree(os.TempDir())

	if err != nil {
		return err
	}

	// Model a native write without running a build or writing to an unexpected input path.
	if config := buildOption(observed.Args, "--config"); insideBuildRoot(os.TempDir(), config) {
		output := filepath.Join(filepath.Dir(config), "generated-state.json")

		if err := os.WriteFile(output, []byte(`{"generated":true}`), 0600); err != nil {
			return err
		}

		call.WroteState = true
	}

	return nil
}

func buildOption(args []string, name string) string {
	index := slices.Index(args, name)

	if index < 0 || index+1 == len(args) {
		return ""
	}

	return args[index+1]
}

func insideBuildRoot(root, candidate string) bool {
	relative, err := filepath.Rel(root, candidate)

	return err == nil && relative != "." && relative != ".." && !strings.HasPrefix(relative, "../")
}

func snapshotBuildTree(root string) (map[string]buildFile, error) {
	tree := os.DirFS(root)
	files := map[string]buildFile{}
	err := fs.WalkDir(tree, ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		info, err := entry.Info()

		if err != nil {
			return err
		}

		file := buildFile{Mode: info.Mode()}

		if info.Mode().IsRegular() {
			data, err := fs.ReadFile(tree, name)

			if err != nil {
				return err
			}

			file.Data = string(data)
		}

		files[name] = file
		return nil
	})

	return files, err
}

func protectBuildInputs(t *testing.T, root string) {
	t.Helper()
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		if entry.IsDir() {
			t.Cleanup(func() {
				if err := os.Chmod(path, 0700); err != nil {
					t.Error(err)
				}
			})

			return os.Chmod(path, 0555)
		}

		return os.Chmod(path, 0444)
	})

	if err != nil {
		t.Fatal(err)
	}
}

func TestOverlayProfileBuildKeepsNativeInputBoundary(t *testing.T) {
	binary := forwardingBinary(t)

	for _, scenario := range []struct {
		name, copyInput string
		bothIgnores     bool
		code            int
	}{
		{"both ignore files", "shared/payload", true, 0},
		{"dockerignore only", "shared/payload", false, 0},
		{"delegated excluded input failure", "excluded", true, 43},
		{"delegated above context failure", "../outside", false, 47},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			config := "monorepo/child/.devcontainer/devcontainer.json"
			command, _ := controlledCommand(t, binary, "build", "--workspace-folder", "./monorepo/child",
				"--config", "./"+config, "--overlay", "./profile", "--additional-features", `{"./extra":{}}`)
			root := command.Dir
			context := filepath.Join(root, "monorepo")
			stage := t.TempDir()
			log := filepath.Join(t.TempDir(), "native-calls.jsonl")
			recipe := fmt.Sprintf("FROM scratch\nCOPY %s /payload\n", scenario.copyInput)
			const lock = `{"features":{}}`

			inputs := map[string]string{
				config:                         `{"build":{"context":"../..","dockerfile":"../Containerfile"},"features":{"./feature":{}}}`,
				"monorepo/child/Containerfile": recipe,
				"monorepo/.dockerignore":       "excluded\n!shared/payload\n",
				"monorepo/shared/payload":      "selected parent input",
				"monorepo/excluded":            excludedMarker,
				"outside":                      outsideMarker,
				"monorepo/child/.devcontainer/devcontainer-lock.json":            lock,
				"monorepo/child/.devcontainer/feature/devcontainer-feature.json": `{"id":"project"}`,
				"monorepo/child/.devcontainer/feature/home/marker":               "project resource",
				"monorepo/child/.devcontainer/extra/devcontainer-feature.json":   `{"id":"extra"}`,
				"monorepo/child/.devcontainer/extra/home/marker":                 "additional resource",
				"profile/devcontainer.json":                                      `{"features":{"./feature":{},"./support":{}}}`,
				"profile/feature/devcontainer-feature.json":                      `{"id":"profile","installsAfter":["./support"]}`,
				"profile/feature/home/marker":                                    "profile resource",
				"profile/support/devcontainer-feature.json":                      `{"id":"support"}`,
				"profile/support/home/marker":                                    "support resource",
			}

			if scenario.bothIgnores {
				inputs["monorepo/.containerignore"] = "excluded\n!different-from-dockerignore\n"
				inputs["monorepo/.dockerignore"] = "!excluded\n!shared/payload\n"
			}

			for name, data := range inputs {
				projectFile(t, root, name, data)
			}

			protectBuildInputs(t, root)
			before, err := snapshotBuildTree(root)

			if err != nil {
				t.Fatal(err)
			}

			command.Env = append(command.Env, "TMPDIR="+stage, "BUILD_OBSERVATIONS="+log,
				fmt.Sprintf("ENDPOINT_EXIT=%d", scenario.code), "ENDPOINT_STDOUT=controlled build output\n")

			var stdout, stderr bytes.Buffer
			command.Stdout, command.Stderr = &stdout, &stderr
			runErr := command.Run()
			var exit *exec.ExitError

			if (scenario.code == 0 && runErr != nil) || (scenario.code != 0 && (!errors.As(runErr, &exit) || exit.ExitCode() != scenario.code)) {
				t.Fatalf("build status: %v; stdout=%q stderr=%q", runErr, &stdout, &stderr)
			}

			if stdout.String() != "controlled build output\n" || stderr.String() != "native diagnostics\n" {
				t.Fatalf("build streams changed: stdout=%q stderr=%q", &stdout, &stderr)
			}

			data, err := os.ReadFile(log)

			if err != nil {
				t.Fatal(err)
			}

			var observed buildCall

			if err := json.Unmarshal(data, &observed); err != nil {
				t.Fatalf("expected exactly one native call (no broadened retry): %v", err)
			}

			assertNativeBuildInputs(t, observed, root, stage, context, inputs, lock, recipe)

			after, err := snapshotBuildTree(root)

			if err != nil || !maps.Equal(before, after) {
				t.Fatalf("protected input tree changed: %v", err)
			}

			entries, err := os.ReadDir(stage)

			if err != nil || len(entries) != 0 {
				t.Fatalf("build left temporary state: %v %v", entries, err)
			}
		})
	}
}

func assertNativeBuildInputs(t *testing.T, call buildCall, root, stage, context string, inputs map[string]string, lock, recipe string) {
	t.Helper()
	workspace := buildOption(call.Args, "--workspace-folder")
	config := buildOption(call.Args, "--config")
	project := filepath.Join(context, "child")
	build, _ := call.Config["build"].(map[string]any)

	if len(call.Args) == 0 || call.Args[0] != "build" || call.Cwd != root ||
		!insideBuildRoot(stage, workspace) || !insideBuildRoot(workspace, config) || !call.WroteState {
		t.Fatalf("native workspace and generated state did not stay in owned staging: cwd=%q argv=%q wrote=%v", call.Cwd, call.Args, call.WroteState)
	}

	if build["context"] != context || build["dockerfile"] != filepath.Join(project, "Containerfile") ||
		call.Config["workspaceMount"] != "source="+project+",target=/workspaces/child,type=bind" ||
		call.Lock != lock || call.Recipe != recipe {
		t.Fatalf("native build inputs lost their original bases: build=%v mount=%v lock=%q recipe=%q", build, call.Config["workspaceMount"], call.Lock, call.Recipe)
	}

	wantContext := map[string]string{
		".dockerignore":  inputs["monorepo/.dockerignore"],
		"shared/payload": "selected parent input",
	}

	if ignore, present := inputs["monorepo/.containerignore"]; present {
		wantContext[".containerignore"] = ignore
	}

	if !maps.Equal(call.Context, wantContext) {
		t.Fatalf("native context inputs changed: got %q, want %q", call.Context, wantContext)
	}

	for name, file := range call.Staging {
		if strings.Contains(file.Data, excludedMarker) || strings.Contains(file.Data, outsideMarker) {
			t.Fatalf("protected build-context bytes were copied into staging: %s", name)
		}
	}

	payloads := map[string]string{}
	references := map[string]string{}

	for reference, metadata := range call.Metadata {
		id, _ := metadata["id"].(string)
		references[id] = reference
		payloads[id] = call.Payloads[reference]
	}

	if !maps.Equal(payloads, map[string]string{"project": "project resource", "profile": "profile resource",
		"support": "support resource", "extra": "additional resource"}) {
		t.Fatalf("selected Feature resources changed: %q", payloads)
	}

	order, _ := call.Metadata[references["profile"]]["installsAfter"].([]any)

	if len(order) != 1 || order[0] != references["support"] {
		t.Fatalf("profile ordering no longer refers to the staged support Feature: %v", order)
	}

	var additional map[string]json.RawMessage

	if err := json.Unmarshal([]byte(buildOption(call.Args, "--additional-features")), &additional); err != nil ||
		len(additional) != 3 || additional[references["profile"]] == nil || additional[references["support"]] == nil ||
		additional[references["extra"]] == nil {
		t.Fatalf("native additional Feature selection changed: %v %v", additional, err)
	}
}
