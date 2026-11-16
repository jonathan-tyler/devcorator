package core

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
)

// CombineFeatures preserves native reference identities and rejects ambiguous additional options.
func CombineFeatures(objects ...map[string]json.RawMessage) (map[string]json.RawMessage, error) {
	combined := map[string]json.RawMessage{}

	for _, object := range objects {
		for reference, raw := range object {
			var value any

			if reference == "" || json.Unmarshal(raw, &value) != nil {
				return nil, fmt.Errorf("additional Features require nonempty references and native options")
			}

			switch value.(type) {
			case bool, string, map[string]any:
			default:
				return nil, fmt.Errorf("additional Feature options must be boolean, string or object")
			}

			if previous, present := combined[reference]; present && !EqualOptions(previous, raw) {
				return nil, fmt.Errorf("conflicting additional Feature options for %q", reference)
			}

			combined[reference] = raw
		}
	}

	return combined, nil
}

func EqualOptions(left, right json.RawMessage) bool {
	var a, b any
	_ = json.Unmarshal(left, &a)
	_ = json.Unmarshal(right, &b)
	return reflect.DeepEqual(a, b)
}

func ValidateProfile(profile map[string]json.RawMessage) error {
	return validateProfile(profile)
}

func AdmitCLI(ctx context.Context, cli InstalledCLI) error {
	return admitCLI(ctx, cli)
}
