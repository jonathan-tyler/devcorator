package core

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

// MountFields describes a native declaration for comparison only. Forward the original value.
func MountFields(value any) (map[string]string, error) {
	fields := map[string]string{}

	switch mount := value.(type) {
	case string:
		reader := csv.NewReader(strings.NewReader(mount))
		reader.FieldsPerRecord = -1
		parts, err := reader.Read()

		if err != nil {
			return nil, fmt.Errorf("mount string requires native comma-separated options")
		}

		if _, err := reader.Read(); err != io.EOF {
			return nil, fmt.Errorf("mount string requires one native declaration")
		}

		for _, part := range parts {
			key, value, _ := strings.Cut(part, "=")

			switch key {
			case "src":
				key = "source"
			case "dst", "destination":
				key = "target"
			case "ro":
				key = "readonly"
			}

			if key == "" {
				return nil, fmt.Errorf("mount string contains an empty option")
			}

			if _, exists := fields[key]; exists {
				return nil, fmt.Errorf("mount string contains a repeated option; use one value per option")
			}

			fields[key] = value
		}
	case map[string]any:
		for key, value := range mount {
			if key != "type" && key != "source" && key != "target" {
				return nil, fmt.Errorf("mount objects allow only type, source and target; use a native string for access options")
			}

			text, ok := value.(string)

			if !ok {
				return nil, fmt.Errorf("mount object fields must be strings")
			}

			fields[key] = text
		}

		if fields["type"] != "bind" && fields["type"] != "volume" {
			return nil, fmt.Errorf("mount object type must be bind or volume")
		}
	default:
		return nil, fmt.Errorf("mount entry must be a native string or object")
	}

	if fields["target"] == "" {
		return nil, fmt.Errorf("mount requires a nonempty native target (target, dst or destination in a string)")
	}

	return fields, nil
}

func ProfileMounts(raw json.RawMessage) ([]any, error) {
	if raw == nil {
		return nil, nil
	}

	var mounts []any

	if json.Unmarshal(raw, &mounts) != nil || mounts == nil {
		return nil, fmt.Errorf("profile mounts must be an array of native mount strings or objects")
	}

	for index, mount := range mounts {
		if _, err := MountFields(mount); err != nil {
			return nil, fmt.Errorf("profile mounts[%d]: %w", index, err)
		}
	}

	return mounts, nil
}
