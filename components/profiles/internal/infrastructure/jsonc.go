package infrastructure

import (
	"encoding/json"
	"fmt"
	"os"
)

// Read comments and trailing commas without changing string values or their escapes.
func readObject(path string) (map[string]json.RawMessage, error) {
	data, err := os.ReadFile(path)

	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}

	if err := stripJSONC(data); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}

	var object map[string]json.RawMessage

	if err := json.Unmarshal(data, &object); err != nil || object == nil {
		return nil, fmt.Errorf("parse %s: expected a JSONC object: %v", path, err)
	}

	return object, nil
}

// Replace JSONC syntax with spaces so token offsets still address the original bytes.
func stripJSONC(data []byte) error {
	inString := false
	escaped := false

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
				return fmt.Errorf("unclosed JSONC comment")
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
			next := index + 1

			for next < len(data) && (data[next] == ' ' || data[next] == '\n' || data[next] == '\r' || data[next] == '\t') {
				next++
			}

			if next < len(data) && (data[next] == '}' || data[next] == ']') {
				data[index] = ' '
			}
		}
	}

	return nil
}
