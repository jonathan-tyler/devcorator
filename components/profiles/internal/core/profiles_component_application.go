package core

import (
	"context"
	"encoding/json"
	"fmt"
)

type ApplyRequest struct {
	WorkspaceFolder   string
	ProfileFolder     string
	AuthSecret        string
	DockerPath        string
	DockerComposePath string
	Config            string
	OverrideConfig    string
	Arguments         []string
	AdditionalInputs  []string
}

type Environment struct {
	ContainerID        string `json:"containerId"`
	WorkspaceFolder    string `json:"workspaceFolder"`
	EffectiveWorkspace string `json:"effectiveWorkspace"`
	EffectiveConfig    string `json:"effectiveConfig"`
	Reused             bool   `json:"reused"`
}

// NativeUpResult is advisory only; the delegated process owns stdout and success status.
type NativeUpResult struct {
	ContainerID string
	Reuse       string
}

type Selection struct {
	Request ApplyRequest
	Profile map[string]json.RawMessage
}

type Effective struct {
	Workspace string
	Config    string
}

type Existing struct {
	ContainerID string
	AuthSecret  string
	Effective   Effective
}

type Sources interface {
	Select(ApplyRequest) (Selection, error)
	ValidateMounts(Selection) error
	PrepareDefinition(context.Context, Selection) (Effective, error)
}

type Runtime interface {
	Verify(context.Context, ApplyRequest) error
	Find(context.Context, ApplyRequest) (Existing, error)
	Start(context.Context, ApplyRequest, Effective) (string, error)
}

type ProfilesComponentApplication struct {
	Sources Sources
	Runtime Runtime
	CLI     InstalledCLI
}

func (application ProfilesComponentApplication) Apply(ctx context.Context, request ApplyRequest) (Environment, error) {
	selection, err := application.Sources.Select(request)

	if err != nil {
		return Environment{}, err
	}

	if err := ValidateProfile(selection.Profile); err != nil {
		return Environment{}, err
	}

	if err := application.Sources.ValidateMounts(selection); err != nil {
		return Environment{}, err
	}

	if len(request.AdditionalInputs) > 0 {
		var profileFeatures map[string]json.RawMessage
		_ = json.Unmarshal(selection.Profile["features"], &profileFeatures)
		objects := []map[string]json.RawMessage{profileFeatures}

		for _, input := range request.AdditionalInputs {
			var object map[string]json.RawMessage

			if json.Unmarshal([]byte(input), &object) != nil || object == nil {
				return Environment{}, fmt.Errorf("--additional-features requires a JSON object")
			}

			objects = append(objects, object)
		}

		if _, err := CombineFeatures(objects...); err != nil {
			return Environment{}, err
		}
	}

	request = selection.Request

	if err := admitCLI(ctx, application.CLI); err != nil {
		return Environment{}, err
	}

	if err := application.Runtime.Verify(ctx, request); err != nil {
		return Environment{}, err
	}

	existing, err := application.Runtime.Find(ctx, request)

	if err != nil {
		return Environment{}, err
	}

	effective := existing.Effective
	reused := existing.ContainerID != ""

	if reused && existing.AuthSecret != request.AuthSecret {
		return Environment{}, fmt.Errorf("existing environment has a different auth-secret binding; reuse is not an update")
	}

	if !reused {
		effective, err = application.Sources.PrepareDefinition(ctx, selection)

		if err != nil {
			return Environment{}, err
		}
	}

	id, err := application.Runtime.Start(ctx, request, effective)

	if err != nil {
		return Environment{}, err
	}

	return Environment{ContainerID: id, WorkspaceFolder: request.WorkspaceFolder,
		EffectiveWorkspace: effective.Workspace, EffectiveConfig: effective.Config, Reused: reused}, nil
}

func validateProfile(profile map[string]json.RawMessage) error {
	for field, value := range profile {
		switch field {
		case "name":
			var name string

			if json.Unmarshal(value, &name) != nil || string(value) == "null" {
				return fmt.Errorf("profile name must be a string")
			}
		case "features":
			var features map[string]json.RawMessage

			if json.Unmarshal(value, &features) != nil || features == nil {
				return fmt.Errorf("profile features must be an object")
			}

			for reference, options := range features {
				var value any
				_ = json.Unmarshal(options, &value)

				switch value.(type) {
				case bool, string, map[string]any:
				default:
					return fmt.Errorf("profile Feature %q must have native boolean, string or object options", reference)
				}
			}
		case "mounts":
			if _, err := ProfileMounts(value); err != nil {
				return err
			}
		default:
			return fmt.Errorf("unsupported profile field %q; only name, features and mounts are allowed", field)
		}
	}

	if _, present := profile["features"]; !present {
		return fmt.Errorf("profile requires native features")
	}

	return nil
}
