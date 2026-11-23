package infrastructure

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/jonathan-tyler/devcorator/components/profiles/internal/core"
)

//go:embed podman-provider.sh
var podmanProvider []byte

func projectConfig(workspace string) (string, error) {
	for _, relative := range []string{".devcontainer/devcontainer.json", ".devcontainer.json"} {
		path := filepath.Join(workspace, relative)

		if _, err := os.Stat(path); err == nil {
			return path, nil
		} else if !os.IsNotExist(err) {
			return "", fmt.Errorf("read project definition: %w", err)
		}
	}

	return "", fmt.Errorf("project requires .devcontainer/devcontainer.json or .devcontainer.json: %w", os.ErrNotExist)
}

func sourceConfig(request core.ApplyRequest) (string, error) {
	if request.Config != "" {
		return request.Config, nil
	}

	path, err := projectConfig(request.WorkspaceFolder)

	if errors.Is(err, os.ErrNotExist) && request.OverrideConfig != "" {
		return filepath.Join(request.WorkspaceFolder, ".devcontainer", "devcontainer.json"), nil
	}

	return path, err
}

func (native NativeEnvironment) PrepareDefinition(ctx context.Context, selection core.Selection) (core.Effective, error) {
	request := selection.Request
	original, err := sourceConfig(request)

	if err != nil {
		return core.Effective{}, native.definitionError(ctx, request, err)
	}

	contents := original

	if request.OverrideConfig != "" {
		contents = request.OverrideConfig
	}

	object, err := readObject(contents)

	if err != nil {
		return core.Effective{}, native.definitionError(ctx, request, err)
	}

	additionalFeatures, release, err := AdditionalFeatures(request.ProfileFolder, request.WorkspaceFolder, original, contents, request.AdditionalInputs, native.Diagnostics)
	defer release()

	if err != nil {
		return core.Effective{}, err
	}

	var config map[string]any
	encoded, _ := json.Marshal(object)
	_ = json.Unmarshal(encoded, &config)
	image, ok := config["image"].(string)

	if request.AuthSecret != "" && (!ok || image == "") {
		return core.Effective{}, fmt.Errorf("runtime auth requires an image-based project with a native image")
	}

	// Keep workspace substitutions and the invocation-context cwd across the CLI's source boundary.
	config = substituteWorkspace(config, request.WorkspaceFolder).(map[string]any)
	rebaseBuildInputs(config, filepath.Dir(original))

	if initialize, present := config["initializeCommand"]; present {
		wrapped, err := initializeInWorkspace(initialize, request.WorkspaceFolder)

		if err != nil {
			return core.Effective{}, err
		}

		config["initializeCommand"] = wrapped
	}

	workspaceFolder, present := config["workspaceFolder"]

	if !present {
		workspaceFolder = "/workspaces/" + filepath.Base(request.WorkspaceFolder)
		config["workspaceFolder"] = workspaceFolder
	}

	if _, present := config["workspaceMount"]; !present {
		config["workspaceMount"] = "source=" + request.WorkspaceFolder + ",target=" + fmt.Sprint(workspaceFolder) + ",type=bind"
	}

	if err := applyProfileMounts(config, selection); err != nil {
		return core.Effective{}, err
	}

	effectiveDirectory, err := os.MkdirTemp("", "devcorator-effective-")

	if err != nil {
		return core.Effective{}, fmt.Errorf("create disposable effective state: %w", err)
	}

	// Retain only completed state; failed staging has not been handed to the engine.
	completed := false
	defer func() {
		if !completed {
			_ = os.RemoveAll(effectiveDirectory)
		}
	}()

	directory := filepath.Join(effectiveDirectory, ".devcontainer")

	if err := os.Mkdir(directory, 0700); err != nil {
		return core.Effective{}, err
	}

	// The image-based CLI does not expose build options. Bound its engine adapter, not project policy.
	if err := os.WriteFile(filepath.Join(effectiveDirectory, "podman-provider"), podmanProvider, 0700); err != nil {
		return core.Effective{}, err
	}

	features := map[string]json.RawMessage{}
	var projectFeatures map[string]json.RawMessage

	if raw, present := object["features"]; present {
		if err := json.Unmarshal(raw, &projectFeatures); err != nil {
			return core.Effective{}, fmt.Errorf("project features must be an object: %w", err)
		}
	}

	additional := map[string]json.RawMessage{}

	for index, source := range []struct {
		folder   string
		features map[string]json.RawMessage
	}{{filepath.Dir(original), projectFeatures}, {filepath.Dir(original), additionalFeatures}} {
		keys := make([]string, 0, len(source.features))

		for key := range source.features {
			keys = append(keys, key)
		}

		sort.Strings(keys)

		localFeatures := map[string]string{}

		for number, reference := range keys {
			key := reference

			if strings.HasPrefix(reference, "./") || strings.HasPrefix(reference, "../") {
				key = fmt.Sprintf("./sources/%d/%d/%s", index, number, filepath.Base(reference))
				path := filepath.Join(source.folder, reference)

				if err := copyTree(path, filepath.Join(directory, key)); err != nil {
					return core.Effective{}, fmt.Errorf("stage local Feature %q: %w", reference, err)
				}

				localFeatures[reference] = key
			} else if strings.HasPrefix(reference, "/") || !strings.Contains(reference, "/") || strings.Contains(reference, "://") {
				return core.Effective{}, fmt.Errorf("Feature %q must be a native relative local source or OCI reference", reference)
			}

			if _, collision := features[key]; collision {
				if !core.EqualOptions(features[key], source.features[reference]) {
					fmt.Fprintln(native.Diagnostics, "Warning: project options win for a conflicting additional Feature")
				}

				if index == 1 {
					additional[key] = features[key]
				}

				continue
			}

			features[key] = source.features[reference]

			if index == 1 {
				additional[key] = source.features[reference]
			}
		}

		// Ordering references share the selecting definition's root, not another source's root.
		for _, key := range localFeatures {
			if err := rewriteFeatureOrdering(filepath.Join(directory, key), localFeatures); err != nil {
				return core.Effective{}, fmt.Errorf("stage local Feature ordering: %w", err)
			}
		}

		if order, present := config["overrideFeatureInstallOrder"]; index == 0 && present {
			references, err := stringArray(order)

			if err != nil {
				return core.Effective{}, fmt.Errorf("project overrideFeatureInstallOrder: %w", err)
			}

			for index, reference := range references {
				if staged, present := localFeatures[reference]; present {
					references[index] = staged
				}
			}

			config["overrideFeatureInstallOrder"] = references
		}
	}

	config["features"] = features
	additionalData, err := json.Marshal(additional)

	if err != nil {
		return core.Effective{}, err
	}

	if err := os.WriteFile(filepath.Join(effectiveDirectory, "additional-features.json"), additionalData, 0600); err != nil {
		return core.Effective{}, err
	}

	runArgs, err := stringArray(config["runArgs"])

	if err != nil {
		return core.Effective{}, fmt.Errorf("project runArgs: %w", err)
	}

	if request.AuthSecret != "" {
		binding, account, err := native.authBinding(ctx, image, config, request.AuthSecret)

		if err != nil {
			return core.Effective{}, err
		}

		runArgs = append(runArgs, binding)
		metadata, err := json.Marshal(account)

		if err != nil {
			return core.Effective{}, err
		}

		if err := os.WriteFile(filepath.Join(effectiveDirectory, "auth-account.json"), metadata, 0600); err != nil {
			return core.Effective{}, err
		}
	}

	runArgs = append(runArgs, "--label=devcorator.effective="+effectiveDirectory,
		"--label=devcorator.effective-config="+filepath.Join(directory, "devcontainer.json"),
		"--label=devcorator.auth-secret="+request.AuthSecret)

	config["runArgs"] = runArgs
	path := filepath.Join(directory, "devcontainer.json")
	data, err := json.MarshalIndent(config, "", "  ")

	if err != nil {
		return core.Effective{}, err
	}

	if err := os.WriteFile(path, data, 0600); err != nil {
		return core.Effective{}, err
	}

	lockname := "devcontainer-lock.json"

	if strings.HasPrefix(filepath.Base(original), ".") {
		lockname = ".devcontainer-lock.json"
	}

	lock, err := os.ReadFile(filepath.Join(filepath.Dir(original), lockname))

	if err == nil {
		if err := os.WriteFile(filepath.Join(directory, "devcontainer-lock.json"), lock, 0600); err != nil {
			return core.Effective{}, err
		}
	} else if !os.IsNotExist(err) {
		return core.Effective{}, fmt.Errorf("read project lockfile: %w", err)
	}

	completed = true

	return core.Effective{Workspace: effectiveDirectory, Config: path}, nil
}

// Let the admitted CLI diagnose a missing or unreadable ordinary definition. Discovery
// alternatives must not turn native lookup failure into a different selection.
func (native NativeEnvironment) definitionError(ctx context.Context, request core.ApplyRequest, sourceError error) error {
	args := []string{"read-configuration", "--workspace-folder", request.WorkspaceFolder}

	if request.Config != "" {
		args = append(args, "--config", request.Config)
	}

	if request.OverrideConfig != "" {
		args = append(args, "--override-config", request.OverrideConfig)
	}

	native.Output = nil

	if _, err := native.command(ctx, "devcontainer", args...); err != nil {
		return core.DelegatedFailure{Err: err}
	}

	return sourceError
}

func rebaseBuildInputs(config map[string]any, directory string) {
	absolute := func(value string) string {
		if filepath.IsAbs(value) || strings.Contains(value, "://") {
			return value
		}

		path, _ := filepath.Abs(filepath.Join(directory, value))
		return path
	}

	if build, present := config["build"].(map[string]any); present {
		context, present := build["context"].(string)

		if !present {
			context = "."
		}

		build["context"] = absolute(context)

		dockerfile, present := build["dockerfile"].(string)

		if !present {
			dockerfile = "Dockerfile"
		}

		build["dockerfile"] = absolute(dockerfile)
	}

	if dockerfile, present := config["dockerFile"].(string); present {
		config["dockerFile"] = absolute(dockerfile)
		context, present := config["context"].(string)

		if !present {
			context = "."
		}

		config["context"] = absolute(context)
	}

	switch files := config["dockerComposeFile"].(type) {
	case string:
		config["dockerComposeFile"] = absolute(files)
	case []any:
		for index, file := range files {
			if path, ok := file.(string); ok {
				files[index] = absolute(path)
			}
		}
	}
}

func rewriteFeatureOrdering(directory string, references map[string]string) error {
	path := filepath.Join(directory, "devcontainer-feature.json")
	metadata, err := readObject(path)

	if err != nil {
		return err
	}

	raw, present := metadata["installsAfter"]

	if !present {
		return nil
	}

	var value any

	if err := json.Unmarshal(raw, &value); err != nil {
		return fmt.Errorf("local Feature installsAfter: %w", err)
	}

	if value == nil {
		return fmt.Errorf("local Feature installsAfter must be an array of strings")
	}

	dependencies, err := stringArray(value)

	if err != nil {
		return fmt.Errorf("local Feature installsAfter: %w", err)
	}

	changed := false

	for index, dependency := range dependencies {
		if staged, selected := references[dependency]; selected {
			dependencies[index] = staged
			changed = true
		}
	}

	if !changed {
		return nil
	}

	metadata["installsAfter"], err = json.Marshal(dependencies)

	if err != nil {
		return err
	}

	data, err := json.MarshalIndent(metadata, "", "  ")

	if err != nil {
		return err
	}

	return os.WriteFile(path, data, 0600)
}

func stringArray(value any) ([]string, error) {
	if value == nil {
		return nil, nil
	}

	array, ok := value.([]any)

	if !ok {
		return nil, fmt.Errorf("expected an array of strings")
	}

	result := make([]string, 0, len(array))

	for _, value := range array {
		text, ok := value.(string)

		if !ok {
			return nil, fmt.Errorf("expected an array of strings")
		}

		result = append(result, text)
	}

	return result, nil
}

func substituteWorkspace(value any, workspace string) any {
	switch typed := value.(type) {
	case string:
		return strings.NewReplacer("${localWorkspaceFolder}", workspace,
			"${localWorkspaceFolderBasename}", filepath.Base(workspace)).Replace(typed)
	case []any:
		for index := range typed {
			typed[index] = substituteWorkspace(typed[index], workspace)
		}
	case map[string]any:
		for key := range typed {
			typed[key] = substituteWorkspace(typed[key], workspace)
		}
	}

	return value
}

func initializeInWorkspace(value any, workspace string) (any, error) {
	if parallel, ok := value.(map[string]any); ok {
		for name, entry := range parallel {
			wrapped, err := initializeInWorkspace(entry, workspace)

			if err != nil {
				return nil, err
			}

			parallel[name] = wrapped
		}

		return parallel, nil
	}

	if text, ok := value.(string); ok {
		return []string{"/bin/sh", "-c", `cd "$1" && exec /bin/sh -c "$2"`, "initialize", workspace, text}, nil
	}

	array, err := stringArray(value)

	if err != nil || len(array) == 0 {
		return nil, fmt.Errorf("initializeCommand requires a native string, nonempty argv array, or parallel object")
	}

	return append([]string{"/bin/sh", "-c", `cd "$1" && shift && exec "$@"`, "initialize", workspace}, array...), nil
}

func copyTree(source, destination string) error {
	return filepath.WalkDir(source, func(path string, entry os.DirEntry, walkError error) error {
		if walkError != nil {
			return walkError
		}

		relative, err := filepath.Rel(source, path)

		if err != nil {
			return err
		}

		target := filepath.Join(destination, relative)
		info, err := entry.Info()

		if err != nil {
			return err
		}

		if entry.IsDir() {
			return os.MkdirAll(target, 0700)
		}

		if !info.Mode().IsRegular() {
			return fmt.Errorf("local source must contain regular files/directories, not %s", path)
		}

		input, err := os.Open(path)

		if err != nil {
			return err
		}

		defer input.Close()
		output, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, info.Mode().Perm())

		if err != nil {
			return err
		}

		_, copyError := io.Copy(output, input)
		closeError := output.Close()

		if copyError != nil {
			return copyError
		}

		return closeError
	})
}
