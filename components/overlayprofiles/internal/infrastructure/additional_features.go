package infrastructure

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/jonathan-tyler/devcorator/components/overlayprofiles/internal/core"
)

func AdditionalFeatures(profile, workspace, config, contents string, inputs []string, diagnostics io.Writer) (result map[string]json.RawMessage, release func(), resultErr error) {
	release = func() {}
	defer func() {
		if resultErr != nil {
			release()
		}
	}()

	objects := []map[string]json.RawMessage{}

	if profile != "" {
		object, err := readObject(filepath.Join(profile, "devcontainer.json"))

		if err != nil {
			return nil, release, err
		}

		if err := core.ValidateOverlayProfile(object); err != nil {
			return nil, release, err
		}

		var features map[string]json.RawMessage
		_ = json.Unmarshal(object["features"], &features)
		objects = append(objects, features)
	}

	for _, input := range inputs {
		var object map[string]json.RawMessage

		if json.Unmarshal([]byte(input), &object) != nil || object == nil {
			return nil, release, fmt.Errorf("--additional-features requires a JSON object")
		}

		objects = append(objects, object)
	}

	combined, err := core.CombineFeatures(objects...)

	if err != nil || len(combined) == 0 {
		return combined, release, err
	}

	if config == "" {
		config, err = projectConfig(workspace)

		if err != nil {
			return nil, release, err
		}
	}

	project, err := readObject(contents)

	if err != nil {
		return nil, release, err
	}

	var features map[string]json.RawMessage

	if raw, present := project["features"]; present {
		if json.Unmarshal(raw, &features) != nil || features == nil {
			return nil, release, fmt.Errorf("project features must be an object")
		}
	}

	// A local overlay profile reference retains its own directory, not the project's directory.
	profileFeatures := map[string]json.RawMessage{}

	if len(objects) > 0 && profile != "" {
		profileFeatures = objects[0]
	}

	staging := ""
	localReferences := map[string]string{}
	result = map[string]json.RawMessage{}

	for reference, options := range combined {
		key := reference

		if strings.HasPrefix(reference, "./") || strings.HasPrefix(reference, "../") {
			if _, selected := profileFeatures[reference]; selected {
				if staging == "" {
					staging, err = os.MkdirTemp("", "devcorator-feature-sources-")

					if err != nil {
						return nil, release, err
					}

					release = func() { _ = os.RemoveAll(staging) }
				}

				absolute := filepath.Join(staging, fmt.Sprint(len(localReferences)), filepath.Base(reference))

				if err := copyTree(filepath.Join(profile, reference), absolute); err != nil {
					return nil, release, fmt.Errorf("stage overlay profile Feature: %w", err)
				}

				configDirectory, err := filepath.Abs(filepath.Dir(config))

				if err != nil {
					return nil, release, err
				}

				relative, err := filepath.Rel(configDirectory, absolute)

				if err != nil {
					return nil, release, err
				}

				key = "./" + filepath.ToSlash(relative)
				localReferences[reference] = key
			}
		}

		if projectOptions, present := features[key]; present {
			if !core.EqualOptions(projectOptions, options) {
				fmt.Fprintln(diagnostics, "Warning: project options win for a conflicting additional Feature")
			}

			options = projectOptions
		}

		result[key] = options
	}

	for _, reference := range localReferences {
		path := filepath.Join(filepath.Dir(config), reference)

		if err := rewriteFeatureOrdering(path, localReferences); err != nil {
			return nil, release, fmt.Errorf("stage local Feature ordering: %w", err)
		}
	}

	return result, release, nil
}
