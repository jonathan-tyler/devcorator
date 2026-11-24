// Package jsonc normalizes comments and trailing commas without interpreting values.
package jsonc

import "errors"

// Report describes syntax that callers may choose to reject before JSON decoding.
type Report struct {
	MissingValueBeforeComma bool
}

// Normalize blanks comments and trailing commas in data, preserving its length and string bytes.
// It reports commas without preceding values rather than choosing their acceptance policy.
// Other invalid JSON is left for the caller's decoder. An unclosed block comment is an error.
func Normalize(data []byte) (Report, error) {
	var quoted stringState

	for index := 0; index < len(data); index++ {
		if quoted.consume(data[index]) || data[index] != '/' || index+1 >= len(data) {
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
				return Report{}, errors.New("unclosed JSONC comment")
			}

			data[index], data[index+1] = ' ', ' '
			index++
		}
	}

	quoted = stringState{}
	report := Report{}

	for index, character := range data {
		if quoted.consume(character) || character != ',' {
			continue
		}

		previous := index - 1

		for previous >= 0 && whitespace(data[previous]) {
			previous--
		}

		if previous < 0 || data[previous] == '{' || data[previous] == '[' || data[previous] == ',' || data[previous] == ':' {
			report.MissingValueBeforeComma = true
		}

		next := index + 1

		for next < len(data) && whitespace(data[next]) {
			next++
		}

		if next < len(data) && (data[next] == '}' || data[next] == ']') {
			data[index] = ' '
		}
	}

	return report, nil
}

type stringState struct {
	inString bool
	escaped  bool
}

// Consume identifies string bytes, including both delimiters, without decoding escapes.
func (state *stringState) consume(character byte) bool {
	if !state.inString {
		state.inString = character == '"'
		return state.inString
	}

	if state.escaped {
		state.escaped = false
	} else if character == '\\' {
		state.escaped = true
	} else if character == '"' {
		state.inString = false
	}

	return true
}

func whitespace(character byte) bool {
	return character == ' ' || character == '\n' || character == '\r' || character == '\t'
}
