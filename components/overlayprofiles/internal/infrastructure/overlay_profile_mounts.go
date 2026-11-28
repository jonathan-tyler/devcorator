package infrastructure

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"

	"github.com/jonathan-tyler/devcorator/components/overlayprofiles/internal/core"
)

// ValidateMounts also runs on the component reuse path, without restaging Features.
func (native NativeEnvironment) ValidateMounts(selection core.Selection) error {
	mounts, err := core.OverlayProfileMounts(selection.OverlayProfile["mounts"])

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

	return applyOverlayProfileMounts(config, selection)
}

var localMountEnvironment = regexp.MustCompile(`\$\{(?:localEnv|env):([^}]+)\}`)

func mountLocalVariables(text, workspace string) string {
	text = substituteWorkspace(text, workspace).(string)

	return localMountEnvironment.ReplaceAllStringFunc(text, func(variable string) string {
		_, body, _ := strings.Cut(strings.TrimSuffix(variable, "}"), ":")
		parts := strings.Split(body, ":")
		name, fallback := parts[0], ""

		if len(parts) > 1 {
			fallback = parts[1]
		}

		value, present := os.LookupEnv(name)

		if !present {
			return fallback
		}

		return value
	})
}

type comparedMount struct {
	target  string
	options map[string][]string
}

// Inspect destinations and retain every option for conservative equivalence comparison.
// This does not validate source syntax, option names/values, or runtime mount semantics.
// Even native-invalid declarations with assessable destinations go to the native consumer.
func mountComparison(value any, workspace, containerFolder string) (comparedMount, error) {
	fields := map[string][]string{}
	resolve := func(text string) string {
		text = mountLocalVariables(text, workspace)

		return strings.NewReplacer("${containerWorkspaceFolder}", containerFolder,
			"${containerWorkspaceFolderBasename}", path.Base(containerFolder)).Replace(text)
	}

	switch mount := value.(type) {
	case string:
		reader := csv.NewReader(strings.NewReader(resolve(mount)))
		reader.FieldsPerRecord = -1
		reader.LazyQuotes = true
		parts, err := reader.Read()

		if err != nil {
			return comparedMount{}, fmt.Errorf("cannot assess mount destination for safe composition")
		}

		if _, err := reader.Read(); err != io.EOF {
			return comparedMount{}, fmt.Errorf("cannot assess multiple mount records for safe composition")
		}

		for _, part := range parts {
			key, value, _ := strings.Cut(part, "=")

			switch key {
			case "src":
				key = "source"
			case "dst", "dest", "destination":
				key = "target"
			case "ro":
				key = "readonly"
			}

			fields[key] = append(fields[key], value)
		}
	case map[string]any:
		for key, value := range mount {
			text, ok := value.(string)

			if !ok {
				return comparedMount{}, fmt.Errorf("cannot assess mount object for safe composition")
			}

			fields[key] = []string{resolve(text)}
		}
	default:
		return comparedMount{}, fmt.Errorf("cannot assess mount declaration for safe composition")
	}

	if len(fields["target"]) == 0 {
		return comparedMount{}, fmt.Errorf("cannot assess mount without a destination for safe composition")
	}

	target := ""

	for index, destination := range fields["target"] {
		if !path.IsAbs(destination) || strings.Contains(destination, "${") {
			return comparedMount{}, fmt.Errorf("cannot assess mount destination: require a resolved absolute container path for safe composition")
		}

		destination = path.Clean(destination)

		if target != "" && target != destination {
			return comparedMount{}, fmt.Errorf("cannot assess differing repeated mount destinations for safe composition")
		}

		target = destination
		fields["target"][index] = destination
	}

	return comparedMount{target: target, options: fields}, nil
}

func applyOverlayProfileMounts(config map[string]any, selection core.Selection) error {
	profile, err := core.OverlayProfileMounts(selection.OverlayProfile["mounts"])

	if err != nil || len(profile) == 0 {
		return err
	}

	workspace := selection.Request.WorkspaceFolder
	containerFolder, _ := config["workspaceFolder"].(string)

	if containerFolder == "" {
		containerFolder = "/workspaces/" + filepath.Base(workspace)
	}

	containerFolder = mountLocalVariables(containerFolder, workspace)
	project, ok := config["mounts"].([]any)

	if config["mounts"] != nil && !ok {
		return fmt.Errorf("project mounts must be an array before adding overlay profile mounts")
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

	known := make([]comparedMount, 0, len(protected)+len(profile))

	for index, mount := range protected {
		fields, err := mountComparison(mount, workspace, containerFolder)

		if err != nil {
			return fmt.Errorf("declared project/workspace mount %d: %w", index, err)
		}

		known = append(known, fields)
	}

	protectedCount := len(known)
	merged := append([]any{}, project...)

	for index, mount := range profile {
		fields, err := mountComparison(mount, workspace, containerFolder)

		if err != nil {
			return fmt.Errorf("overlay profile mounts[%d]: %w", index, err)
		}

		duplicate := false

		for previous, existing := range known {
			target, destination := fields.target, existing.target

			if target == destination {
				if !reflect.DeepEqual(fields, existing) {
					return fmt.Errorf("overlay profile mounts[%d] conflicts with an existing mount target/options; remove the collision or use an equivalent declaration", index)
				}

				duplicate = true
			} else if previous < protectedCount && strings.HasPrefix(destination, strings.TrimSuffix(target, "/")+"/") {
				return fmt.Errorf("overlay profile mounts[%d] covers a declared project/workspace mount; choose a non-shadowing destination", index)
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
