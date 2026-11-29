package core

import (
	"encoding/json"
	"fmt"
)

// Mount shape is overlay profile policy; native string grammar and options are not.
func mountShape(value any) error {
	switch mount := value.(type) {
	case string:
		if mount == "" {
			return fmt.Errorf("mount string must not be empty")
		}
	case map[string]any:
		for key, value := range mount {
			if key != "type" && key != "source" && key != "target" {
				return fmt.Errorf("mount objects allow only type, source and target; use a native string for access options")
			}

			_, ok := value.(string)

			if !ok {
				return fmt.Errorf("mount object fields must be strings")
			}
		}

		if mount["type"] != "bind" && mount["type"] != "volume" {
			return fmt.Errorf("mount object type must be bind or volume")
		}

		if target, _ := mount["target"].(string); target == "" {
			return fmt.Errorf("mount requires a nonempty native target")
		}
	default:
		return fmt.Errorf("mount entry must be a native string or object")
	}

	return nil
}

func OverlayProfileMounts(raw json.RawMessage) ([]any, error) {
	if raw == nil {
		return nil, nil
	}

	var mounts []any

	if json.Unmarshal(raw, &mounts) != nil || mounts == nil {
		return nil, fmt.Errorf("overlay profile mounts must be an array of native mount strings or objects")
	}

	for index, mount := range mounts {
		if err := mountShape(mount); err != nil {
			return nil, fmt.Errorf("overlay profile mounts[%d]: %w", index, err)
		}
	}

	return mounts, nil
}
