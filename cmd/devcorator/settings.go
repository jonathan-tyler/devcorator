package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"

	"github.com/jonathan-tyler/devcorator/internal/jsonc"
)

// Settings remain CLI input, not profile policy or a writable credential store.
func configuredAuthSecret() (string, error) {
	directory := os.Getenv("XDG_CONFIG_HOME")

	if directory == "" {
		home, err := os.UserHomeDir()

		if err != nil {
			return "", fmt.Errorf("locate settings: %w", err)
		}

		directory = filepath.Join(home, ".config")
	}

	path := filepath.Join(directory, "devcorator", "config.jsonc")
	data, err := os.ReadFile(path)

	if os.IsNotExist(err) {
		return "", nil
	}

	if err != nil {
		return "", fmt.Errorf("read settings %s: %w", path, err)
	}

	object, err := settingsObject(data)

	if err != nil {
		return "", fmt.Errorf("parse settings %s: %w", path, err)
	}

	raw, supplied := object["authSecret"]

	if !supplied {
		return "", nil
	}

	var name string

	if json.Unmarshal(raw, &name) != nil || !validSecretName(name) {
		return "", fmt.Errorf("settings %s: authSecret must be a nonempty Podman secret name, not a path or credential value", path)
	}

	return name, nil
}

func validSecretName(name string) bool {
	return regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]*$`).MatchString(name)
}

// Unknown keys remain available for extensions at this same settings path.
func settingsObject(data []byte) (map[string]json.RawMessage, error) {
	report, err := jsonc.Normalize(data)

	if err != nil {
		return nil, err
	}

	if report.MissingValueBeforeComma {
		return nil, fmt.Errorf("expected a value before comma")
	}

	var object map[string]json.RawMessage

	if err := json.Unmarshal(data, &object); err != nil || object == nil {
		// Syntax diagnostics can include user input; never quote a supplied credential value.
		return nil, fmt.Errorf("expected a JSONC object")
	}

	return object, nil
}
