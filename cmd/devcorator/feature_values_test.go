package main_test

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestFeatureValuesReachNativeConsumer(t *testing.T) {
	binary := forwardingBinary(t)
	values := `{"example.test/features/proof:1":null,"example.test/features/proof:2":9007199254740993,"example.test/features/array:1":[false,"value",{"number":42}],"example.test/features/string:1":"native string","example.test/features/boolean:1":false,"example.test/features/object:1":{"nested":[null,1e400]}}`

	for _, operation := range []string{"up", "build", "read-configuration"} {
		for _, source := range []string{"profile", "additional", "combined"} {
			t.Run(operation+"/"+source, func(t *testing.T) {
				command, path := controlledCommand(t, binary, operation)

				if operation == "up" {
					var state string
					command, path, state = controlledUp(t, binary)
					projectFile(t, filepath.Dir(state), filepath.Base(state), `{}`)
				}

				profile := filepath.Join(command.Dir, "profile")
				fragment := `{"features":` + values + `}`

				if source != "additional" {
					command.Args = append(command.Args, "--overlay", profile)
					projectFile(t, profile, "devcontainer.json", fragment)
				}

				if source != "profile" {
					command.Args = append(command.Args, "--additional-features", values,
						`--additional-features={"example.test/features/proof:1":null}`)
				}

				config := filepath.Join(command.Dir, ".devcontainer.json")
				project := `{"image":"example.test/project:1","features":{}}`
				lock := `{"features":{}}`
				settings := filepath.Join(strings.TrimPrefix(command.Env[2], "XDG_CONFIG_HOME="), "devcorator", "config.jsonc")
				sources := map[string]string{config: project,
					filepath.Join(command.Dir, ".devcontainer-lock.json"): lock,
					settings: `{"overlayProfilesDirectory":"unused"}`}

				if source != "additional" {
					sources[filepath.Join(profile, "devcontainer.json")] = fragment
				}

				for path, text := range sources {
					projectFile(t, filepath.Dir(path), filepath.Base(path), text)
				}

				command.Env = append(command.Env, "ENDPOINT_EXIT=37", "ENDPOINT_STDOUT=native rejection bytes\n")

				var stdout, stderr bytes.Buffer

				command.Stdout, command.Stderr = &stdout, &stderr
				err := command.Run()
				exit, ok := err.(*exec.ExitError)

				if !ok || exit.ExitCode() != 37 || stdout.String() != "native rejection bytes\n" || !strings.Contains(stderr.String(), "native diagnostics\n") {
					t.Fatalf("native consumer streams/status: %v stdout=%q stderr=%q", err, &stdout, &stderr)
				}

				observed := observe(t, path)
				count := 0

				for index, argument := range observed.Args {
					if argument == "--additional-features" {
						count++
						assertFeatureValues(t, []byte(observed.Args[index+1]), values)
					}
				}

				wantCount := 1

				if operation == "up" {
					wantCount = 0
				}

				if count != wantCount {
					t.Fatalf("expected %d composed native flags, got %q", wantCount, observed.Args)
				}

				if source != "additional" || operation == "up" {
					data, err := json.Marshal(observed.Features)

					if err != nil {
						t.Fatal(err)
					}

					assertFeatureValues(t, data, values)

					if observed.Lock != lock {
						t.Fatalf("source lock not staged: %q", observed.Lock)
					}
				}

				for path, original := range sources {
					data, err := os.ReadFile(path)

					if err != nil || string(data) != original {
						t.Fatalf("source changed: %s: %s (%v)", path, data, err)
					}
				}
			})
		}
	}
}

func assertFeatureValues(t *testing.T, data []byte, expected string) {
	t.Helper()

	var got, want map[string]json.RawMessage

	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}

	if err := json.Unmarshal([]byte(expected), &want); err != nil {
		t.Fatal(err)
	}

	if len(got) != len(want) {
		t.Fatalf("reference identities changed: got %s, want %s", data, expected)
	}

	for reference, value := range want {
		var compact bytes.Buffer

		if err := json.Compact(&compact, got[reference]); err != nil {
			t.Fatal(err)
		}

		if compact.String() != string(value) {
			t.Fatalf("value changed for %s: got %s, want %s", reference, got[reference], value)
		}
	}
}

func TestFeatureValueComposition(t *testing.T) {
	binary := forwardingBinary(t)

	for _, scenario := range []struct {
		name, left, right, project, want string
		conflict                         bool
	}{
		{name: "equal null", left: `null`, right: `null`, want: `null`},
		{name: "equal arrays", left: `[null,{"enabled":true}]`, right: `[null, {"enabled":true}]`, want: `[null,{"enabled":true}]`},
		{name: "equivalent numbers", left: `42`, right: `42.0`, want: `42.0`},
		{name: "equivalent negative fractions", left: `-0.0120`, right: `-12E-3`, want: `-12E-3`},
		{name: "equivalent exponents", left: `1e400`, right: `10e399`, want: `10e399`},
		{name: "equal nested numbers", left: `[{"n":42.0,"zero":-0}]`, right: `[{"zero":0.0,"n":4.2e1}]`, want: `[{"zero":0.0,"n":4.2e1}]`},
		{name: "equivalent symbolic exponents", left: `1e999999999999999999999`, right: `10e999999999999999999998`, want: `10e999999999999999999998`},
		{name: "unequal numbers", left: `42`, right: `43`, conflict: true},
		{name: "unequal large numbers", left: `9007199254740992`, right: `9007199254740993`, conflict: true},
		{name: "unequal exponents", left: `1e400`, right: `2e400`, conflict: true},
		{name: "unequal small numbers", left: `1e-400`, right: `1e-401`, conflict: true},
		{name: "unequal nested numbers", left: `{"n":9007199254740992}`, right: `{"n":9007199254740993}`, conflict: true},
		{name: "unequal arrays", left: `[null]`, right: `[]`, conflict: true},
		{name: "different types", left: `null`, right: `false`, conflict: true},
		{name: "project null", left: `[42]`, right: `[42]`, project: `null`, want: `null`},
		{name: "project array", left: `42`, right: `42`, project: `[null,43]`, want: `[null,43]`},
		{name: "project large number", left: `9007199254740992`, right: `9007199254740992`, project: `9007199254740993`, want: `9007199254740993`},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			left := `{"example.test/features/shared:1":` + scenario.left + `}`
			right := `{"example.test/features/shared:1":` + scenario.right + `}`
			command, path := controlledCommand(t, binary, "read-configuration", "--additional-features", left, "--additional-features", right)
			project := `{"image":"example.test/project:1","features":{}}`

			if scenario.project != "" {
				project = `{"image":"example.test/project:1","features":{"example.test/features/shared:1":` + scenario.project + `}}`
			}

			config := filepath.Join(command.Dir, ".devcontainer.json")

			projectFile(t, command.Dir, ".devcontainer.json", project)

			temporary := t.TempDir()

			command.Env = append(command.Env, "TMPDIR="+temporary)

			var stdout, stderr bytes.Buffer

			command.Stdout, command.Stderr = &stdout, &stderr
			err := command.Run()

			if scenario.conflict {
				if err == nil || !strings.Contains(stderr.String(), "conflicting additional") || stdout.Len() != 0 {
					t.Fatalf("unequal additional values accepted: %v stdout=%q stderr=%q", err, &stdout, &stderr)
				}

				if _, err := os.Stat(path); !os.IsNotExist(err) {
					t.Fatal("conflict reached native consumer")
				}
			} else {
				if err != nil || stdout.String() != "{\"outcome\":\"success\",\"containerId\":\"controlled-container\"}\n" {
					t.Fatalf("composition: %v stdout=%q stderr=%q", err, &stdout, &stderr)
				}

				warning := strings.Contains(stderr.String(), "Warning: project options win")

				if warning != (scenario.project != "") || strings.Contains(stderr.String(), "\x1b") {
					t.Fatalf("project precedence diagnostic: %q", &stderr)
				}

				observed := observe(t, path)
				count := 0

				for index, argument := range observed.Args {
					if argument == "--additional-features" {
						count++
						assertFeatureValues(t, []byte(observed.Args[index+1]), `{"example.test/features/shared:1":`+scenario.want+`}`)
					}
				}

				if count != 1 {
					t.Fatalf("native consumer received %d additional objects", count)
				}
			}

			data, err := os.ReadFile(config)

			if err != nil || string(data) != project {
				t.Fatalf("source changed: %s (%v)", data, err)
			}

			entries, err := os.ReadDir(temporary)

			if err != nil || len(entries) != 0 {
				t.Fatalf("disposable state retained: %v (%v)", entries, err)
			}
		})
	}
}

func TestFeatureInputFailuresHaveNoEffects(t *testing.T) {
	binary := forwardingBinary(t)

	for _, scenario := range []struct {
		name, profile, input, project, diagnostic string
	}{
		{name: "profile null", profile: `{"features":null}`, diagnostic: "features must be an object"},
		{name: "profile array", profile: `{"features":[]}`, diagnostic: "features must be an object"},
		{name: "profile scalar", profile: `{"features":42}`, diagnostic: "features must be an object"},
		{name: "profile malformed", profile: `{"features":`, diagnostic: "parse"},
		{name: "profile unsupported field", profile: `{"features":{},"image":"unexpected"}`, diagnostic: "unsupported overlay profile field"},
		{name: "additional null", input: `null`, diagnostic: "requires a JSON object"},
		{name: "additional array", input: `[]`, diagnostic: "requires a JSON object"},
		{name: "additional scalar", input: `42`, diagnostic: "requires a JSON object"},
		{name: "additional malformed", input: `{"example.test/features/proof:1":`, diagnostic: "requires a JSON object"},
		{name: "empty reference", input: `{"":null}`, diagnostic: "nonempty references"},
		{name: "project null", project: `{"image":"synthetic","features":null}`, diagnostic: "features must be an object"},
		{name: "project array", project: `{"image":"synthetic","features":[]}`, diagnostic: "features must be an object"},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			profile := t.TempDir()
			fragment, input, project := scenario.profile, scenario.input, scenario.project

			if fragment == "" {
				fragment = `{"features":{}}`
			}

			if input == "" {
				input = `{"example.test/features/proof:1":null}`
			}

			if project == "" {
				project = `{"image":"synthetic","features":{}}`
			}

			command, path := controlledCommand(t, binary, "read-configuration", "--overlay", profile, "--additional-features", input)
			sources := map[string]string{
				filepath.Join(profile, "devcontainer.json"):           fragment,
				filepath.Join(command.Dir, ".devcontainer.json"):      project,
				filepath.Join(command.Dir, ".devcontainer-lock.json"): `{"features":{}}`,
			}

			for path, text := range sources {
				projectFile(t, filepath.Dir(path), filepath.Base(path), text)
			}

			temporary := t.TempDir()

			command.Env = append(command.Env, "TMPDIR="+temporary)

			var stdout, stderr bytes.Buffer

			command.Stdout, command.Stderr = &stdout, &stderr
			err := command.Run()

			if err == nil || !strings.Contains(stderr.String(), scenario.diagnostic) || stdout.Len() != 0 {
				t.Fatalf("invalid input: %v stdout=%q stderr=%q", err, &stdout, &stderr)
			}

			if _, err := os.Stat(path); !os.IsNotExist(err) {
				t.Fatal("invalid input reached native consumer")
			}

			for path, original := range sources {
				data, err := os.ReadFile(path)

				if err != nil || string(data) != original {
					t.Fatalf("source changed: %s: %s (%v)", path, data, err)
				}
			}

			entries, err := os.ReadDir(temporary)

			if err != nil || len(entries) != 0 {
				t.Fatalf("invalid input retained disposable state: %v (%v)", entries, err)
			}
		})
	}
}
