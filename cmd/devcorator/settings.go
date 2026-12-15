package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/jonathan-tyler/devcorator/internal/jsonc"
)

type settings struct {
	DockerPath               string
	DockerComposePath        string
	PodmanStartEventReplay   bool
	OverlayProfilesDirectory string
	AuthSecret               string
}

// Settings remain CLI input, not profile policy or a writable credential store.
func readSettings() (settings, error) {
	directory := os.Getenv("XDG_CONFIG_HOME")

	if directory == "" {
		home, err := os.UserHomeDir()

		if err != nil {
			return settings{}, fmt.Errorf("locate settings: %w", err)
		}

		directory = filepath.Join(home, ".config")
	}

	path := filepath.Join(directory, "devcorator", "config.jsonc")
	base, err := filepath.Abs(filepath.Dir(path))

	if err != nil {
		return settings{}, err
	}

	result := settings{
		DockerPath: "podman", DockerComposePath: "podman-compose", PodmanStartEventReplay: true,
		OverlayProfilesDirectory: filepath.Join(base, "overlay-profiles"),
	}

	data, err := os.ReadFile(path)

	if os.IsNotExist(err) {
		return result, nil
	}

	if err != nil {
		return settings{}, fmt.Errorf("read settings %s: %w", path, err)
	}

	object, err := settingsObject(data)

	if err != nil {
		return settings{}, fmt.Errorf("parse settings %s: %w", path, err)
	}

	for key, target := range map[string]*string{"dockerPath": &result.DockerPath, "dockerComposePath": &result.DockerComposePath, "overlayProfilesDirectory": &result.OverlayProfilesDirectory} {
		raw, supplied := object[key]

		if !supplied {
			continue
		}

		var value string

		if json.Unmarshal(raw, &value) != nil || !validPath(value) {
			return settings{}, fmt.Errorf("settings %s: %s must be a nonempty path or executable name", path, key)
		}

		if !filepath.IsAbs(value) && (key == "overlayProfilesDirectory" || strings.ContainsRune(value, filepath.Separator)) {
			value = filepath.Join(base, value)
		}

		*target = value
	}

	if raw, supplied := object["podmanStartEventReplay"]; supplied {
		var enabled *bool

		if json.Unmarshal(raw, &enabled) != nil || enabled == nil {
			return settings{}, fmt.Errorf("settings %s: podmanStartEventReplay must be a boolean", path)
		}

		result.PodmanStartEventReplay = *enabled
	}

	raw, supplied := object["authSecret"]

	if !supplied {
		return result, nil
	}

	var name string

	if json.Unmarshal(raw, &name) != nil || !validSecretName(name) {
		return settings{}, fmt.Errorf("settings %s: authSecret must be a nonempty Podman secret name, not a path or credential value", path)
	}

	result.AuthSecret = name
	return result, nil
}

func validPath(value string) bool {
	return strings.TrimSpace(value) != "" && !strings.ContainsAny(value, "\x00\n\r")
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
