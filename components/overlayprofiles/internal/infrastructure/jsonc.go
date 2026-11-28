package infrastructure

import (
	"encoding/json"
	"fmt"
	"os"

	"github.com/jonathan-tyler/devcorator/internal/jsonc"
)

func readObject(path string) (map[string]json.RawMessage, error) {
	data, err := os.ReadFile(path)

	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}

	// Preserve overlay profile comma interpretation; only settings rejects the reported missing values.
	if _, err := jsonc.Normalize(data); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}

	var object map[string]json.RawMessage

	if err := json.Unmarshal(data, &object); err != nil || object == nil {
		return nil, fmt.Errorf("parse %s: expected a JSONC object: %v", path, err)
	}

	return object, nil
}
