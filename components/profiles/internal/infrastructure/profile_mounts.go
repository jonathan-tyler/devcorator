package infrastructure

import (
	"encoding/json"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"

	"github.com/jonathan-tyler/devcorator/components/profiles/internal/core"
)

// ValidateMounts also runs on the component reuse path, without restaging Features.
func (native NativeEnvironment) ValidateMounts(selection core.Selection) error {
	mounts, err := core.ProfileMounts(selection.Profile["mounts"])

	if err != nil || len(mounts) == 0 {
		return err
	}

	original, err := sourceConfig(selection.Request)

	if err != nil {
		return err
	}

	if selection.Request.OverrideConfig != "" {
		original = selection.Request.OverrideConfig
	}

	object, err := readObject(original)

	if err != nil {
		return err
	}

	var config map[string]any
	data, _ := json.Marshal(object)
	_ = json.Unmarshal(data, &config)

	return applyProfileMounts(config, selection)
}

var localMountEnvironment = regexp.MustCompile(`\$\{localEnv:([^}]+)\}`)

func mountLocalVariables(text, workspace string) string {
	text = substituteWorkspace(text, workspace).(string)

	return localMountEnvironment.ReplaceAllStringFunc(text, func(variable string) string {
		body := strings.TrimSuffix(strings.TrimPrefix(variable, "${localEnv:"), "}")
		name, fallback, _ := strings.Cut(body, ":")
		value, present := os.LookupEnv(name)

		if !present {
			return fallback
		}

		return value
	})
}

// Resolve only native local variables for safety comparison, never for serialization.
// Sources are not opened, normalized or rebased. The native consumer retains substitution.
func mountComparison(value any, workspace string) (map[string]string, error) {
	var comparison any

	switch mount := value.(type) {
	case string:
		comparison = mountLocalVariables(mount, workspace)
	case map[string]any:
		object := map[string]any{}

		for key, value := range mount {
			text, ok := value.(string)

			if !ok {
				return nil, fmt.Errorf("mount object fields must be strings")
			}

			object[key] = mountLocalVariables(text, workspace)
		}

		comparison = object
	default:
		comparison = value
	}

	fields, err := core.MountFields(comparison)

	if err != nil {
		return nil, err
	}

	target := fields["target"]

	if !path.IsAbs(target) || strings.Contains(target, "${") {
		return nil, fmt.Errorf("mount target must resolve to an absolute container path using native local variables")
	}

	fields["target"] = path.Clean(target)

	return fields, nil
}

func applyProfileMounts(config map[string]any, selection core.Selection) error {
	profile, err := core.ProfileMounts(selection.Profile["mounts"])

	if err != nil || len(profile) == 0 {
		return err
	}

	workspace := selection.Request.WorkspaceFolder
	project, ok := config["mounts"].([]any)

	if config["mounts"] != nil && !ok {
		return fmt.Errorf("project mounts must be an array before adding profile mounts")
	}

	workspaceMount, present := config["workspaceMount"]

	if !present {
		folder, present := config["workspaceFolder"]

		if !present {
			folder = "/workspaces/" + filepath.Base(workspace)
		}

		workspaceMount = "source=" + workspace + ",target=" + fmt.Sprint(folder) + ",type=bind"
	}

	protected := append([]any{}, project...)

	if workspaceMount != "" {
		protected = append(protected, workspaceMount)
	}

	runArgs, err := stringArray(config["runArgs"])

	if err != nil {
		return fmt.Errorf("project runArgs: %w", err)
	}

	for _, arguments := range [][]string{runArgs, selection.Request.Arguments} {
		extra, err := declaredArgumentMounts(arguments, workspace)

		if err != nil {
			return err
		}

		protected = append(protected, extra...)
	}

	known := make([]map[string]string, 0, len(protected)+len(profile))

	for index, mount := range protected {
		fields, err := mountComparison(mount, workspace)

		if err != nil {
			return fmt.Errorf("declared project/workspace mount %d: %w", index, err)
		}

		known = append(known, fields)
	}

	protectedCount := len(known)
	merged := append([]any{}, project...)

	for index, mount := range profile {
		fields, err := mountComparison(mount, workspace)

		if err != nil {
			return fmt.Errorf("profile mounts[%d]: %w", index, err)
		}

		duplicate := false

		for previous, existing := range known {
			target, destination := fields["target"], existing["target"]

			if target == destination {
				if !reflect.DeepEqual(fields, existing) {
					return fmt.Errorf("profile mounts[%d] conflicts with an existing mount target/options; remove the collision or use an equivalent declaration", index)
				}

				duplicate = true
			} else if previous < protectedCount && strings.HasPrefix(destination, strings.TrimSuffix(target, "/")+"/") {
				return fmt.Errorf("profile mounts[%d] covers a declared project/workspace mount; choose a non-shadowing destination", index)
			}
		}

		if !duplicate {
			known = append(known, fields)
			merged = append(merged, substituteWorkspace(mount, workspace))
		}
	}

	config["mounts"] = merged

	return nil
}

// Runtime arguments can declare project facilities outside the mounts property.
func declaredArgumentMounts(args []string, workspace string) ([]any, error) {
	var mounts []any

	for index := 0; index < len(args); index++ {
		if args[index] == "--" {
			break
		}

		key, value, inline := strings.Cut(args[index], "=")

		if strings.HasPrefix(args[index], "-v") && !strings.HasPrefix(args[index], "--") && len(args[index]) > 2 {
			key, value, inline = "-v", strings.TrimPrefix(args[index], "-v"), true
		}

		if key != "--mount" && key != "--volume" && key != "-v" {
			continue
		}

		if !inline {
			index++

			if index == len(args) {
				return nil, fmt.Errorf("declared mount argument requires a value")
			}

			value = args[index]
		}

		if key == "--mount" {
			mounts = append(mounts, value)
			continue
		}

		value = mountLocalVariables(value, workspace)
		parts := strings.Split(value, ":")
		target := parts[0]

		if len(parts) > 1 {
			target = parts[1]
		}

		mounts = append(mounts, map[string]any{"type": "bind", "source": value, "target": target})
	}

	return mounts, nil
}
