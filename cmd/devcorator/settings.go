package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

type settings struct {
	DockerPath        string
	DockerComposePath string
	ProfilesDirectory string
	AuthSecret        string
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

	result := settings{DockerPath: "podman", DockerComposePath: "podman-compose", ProfilesDirectory: filepath.Join(base, "profiles")}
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

	for key, target := range map[string]*string{"dockerPath": &result.DockerPath, "dockerComposePath": &result.DockerComposePath, "profilesDirectory": &result.ProfilesDirectory} {
		raw, supplied := object[key]

		if !supplied {
			continue
		}

		var value string

		if json.Unmarshal(raw, &value) != nil || !validPath(value) {
			return settings{}, fmt.Errorf("settings %s: %s must be a nonempty path or executable name", path, key)
		}

		if !filepath.IsAbs(value) && (key == "profilesDirectory" || strings.ContainsRune(value, filepath.Separator)) {
			value = filepath.Join(base, value)
		}

		*target = value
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

// Remove JSONC comments and trailing commas without interpreting strings as syntax.
// Unknown keys remain available for extensions at this same settings path.
func settingsObject(data []byte) (map[string]json.RawMessage, error) {
	inString, escaped := false, false

	for index := 0; index < len(data); index++ {
		character := data[index]

		if inString {
			if escaped {
				escaped = false
			} else if character == '\\' {
				escaped = true
			} else if character == '"' {
				inString = false
			}

			continue
		}

		if character == '"' {
			inString = true
			continue
		}

		if character != '/' || index+1 >= len(data) {
			continue
		}

		switch data[index+1] {
		case '/':
			for index < len(data) && data[index] != '\n' {
				data[index] = ' '
				index++
			}
		case '*':
			data[index], data[index+1] = ' ', ' '
			index += 2

			for index+1 < len(data) && !(data[index] == '*' && data[index+1] == '/') {
				data[index] = ' '
				index++
			}

			if index+1 >= len(data) {
				return nil, fmt.Errorf("unclosed JSONC comment")
			}

			data[index], data[index+1] = ' ', ' '
			index++
		}
	}

	inString, escaped = false, false

	for index, character := range data {
		if inString {
			if escaped {
				escaped = false
			} else if character == '\\' {
				escaped = true
			} else if character == '"' {
				inString = false
			}
		} else if character == '"' {
			inString = true
		} else if character == ',' {
			previous := index - 1

			for previous >= 0 && (data[previous] == ' ' || data[previous] == '\n' || data[previous] == '\r' || data[previous] == '\t') {
				previous--
			}

			if previous < 0 || data[previous] == '{' || data[previous] == '[' || data[previous] == ',' || data[previous] == ':' {
				return nil, fmt.Errorf("expected a value before comma")
			}

			next := index + 1

			for next < len(data) && (data[next] == ' ' || data[next] == '\n' || data[next] == '\r' || data[next] == '\t') {
				next++
			}

			if next < len(data) && (data[next] == '}' || data[next] == ']') {
				data[index] = ' '
			}
		}
	}

	var object map[string]json.RawMessage

	if err := json.Unmarshal(data, &object); err != nil || object == nil {
		// Syntax diagnostics can include user input; never quote a supplied credential value.
		return nil, fmt.Errorf("expected a JSONC object")
	}

	return object, nil
}
