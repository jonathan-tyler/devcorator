package jsonc_test

import (
	"encoding/json"
	"testing"

	"github.com/jonathan-tyler/devcorator/internal/jsonc"
)

func TestNormalize(t *testing.T) {
	for _, scenario := range []struct {
		name, input, normalized string
		missingValue, unclosed  bool
	}{
		{"object", `{}`, `{}`, false, false},
		{"line comment", "// x\n{\"x\":1,}\r\n", "    \n{\"x\":1 }\r\n", false, false},
		{"block comment", "{/*x\n*/\"x\":[1,\t],}", "{      \"x\":[1 \t] }", false, false},
		{"strings and escapes", `{"x":"// /* ,} \\\"",}`, `{"x":"// /* ,} \\\"" }`, false, false},
		{"empty object comma", `{,}`, `{ }`, true, false},
		{"empty array comma", `[,]`, `[ ]`, true, false},
		{"missing member value", `{"x":,}`, `{"x": }`, true, false},
		{"consecutive commas", `[1,,]`, `[1, ]`, true, false},
		{"leading comma", `,{}`, `,{}`, true, false},
		{"comma after comment", "[/*x*/,\n]", "[      \n]", true, false},
		{"scalar", `42`, `42`, false, false},
		{"null", `null`, `null`, false, false},
		{"invalid escape left to decoder", `"\q"`, `"\q"`, false, false},
		{"unterminated string left to decoder", `"/*`, `"/*`, false, false},
		{"unterminated block", `{} /*`, "", false, true},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			data := []byte(scenario.input)
			report, err := jsonc.Normalize(data)

			if scenario.unclosed {
				if err == nil || err.Error() != "unclosed JSONC comment" {
					t.Fatalf("want unclosed comment: %v", err)
				}

				return
			}

			if err != nil || string(data) != scenario.normalized || report.MissingValueBeforeComma != scenario.missingValue {
				t.Fatalf("normalized=%q report=%+v err=%v", data, report, err)
			}
		})
	}
}

func FuzzNormalizeStrings(f *testing.F) {
	for _, seed := range []string{"// /* */,}", `\\\"`, "Unicode λ and newline\n"} {
		f.Add(seed)
	}

	f.Fuzz(func(t *testing.T, value string) {
		encoded, err := json.Marshal(value)

		if err != nil {
			t.Fatal(err)
		}

		data := append([]byte("/* heading */["), encoded...)
		data = append(data, []byte(", // trailing\n]")...)
		report, err := jsonc.Normalize(data)

		if err != nil || report.MissingValueBeforeComma {
			t.Fatalf("valid string rejected: %+v %v", report, err)
		}

		var got []json.RawMessage

		if err := json.Unmarshal(data, &got); err != nil || len(got) != 1 || string(got[0]) != string(encoded) {
			t.Fatalf("string bytes changed: %s: %v", data, err)
		}
	})
}
