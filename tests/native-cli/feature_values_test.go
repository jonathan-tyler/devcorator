package nativecli_test

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jonathan-tyler/devcorator/tests/internal/labtest"
)

type valueObservation struct {
	Input     json.RawMessage `json:"input"`
	ExitCode  int             `json:"exitCode"`
	Outcome   string          `json:"outcome"`
	Message   string          `json:"message,omitempty"`
	Installed string          `json:"installed"`
}

// Scalar and nested types are native observations, not a second wrapper validity policy.
func (parent *campaign) featureValues(t *testing.T) {
	c := parent.with(t)
	c.feature("value-sources", "probe", "1.0.0", map[string]any{"options": map[string]any{
		"marker":  map[string]any{"type": "string", "default": "probe"},
		"value":   map[string]any{"type": "string", "default": "default"},
		"enabled": map[string]any{"type": "boolean", "default": true},
	}})

	c.Copy(filepath.Join(c.Repo, "tests/native-cli/fixture/value-install.sh"), c.Path("value-sources/probe/install.sh"))
	labtest.Must(t, os.Chmod(c.Path("value-sources/probe/install.sh"), 0755))

	for _, test := range []struct {
		name, raw, installed string
	}{
		{"defaults", `{}`, "probe:default:true\n"},
		{"options", `{"value":"chosen value","enabled":false}`, "probe:chosen value:false\n"},
		{"true", `true`, ""},
		{"false", `false`, ""},
		{"string", `"native string"`, ""},
		{"null", `null`, ""},
		{"integer", `42`, ""},
		{"fraction", `1.25`, ""},
		{"large-integer", `9007199254740993`, ""},
		{"large-exponent", `1e400`, ""},
		{"array", `[false,"value",{"number":42}]`, ""},
		{"empty-array", `[]`, ""},
		{"nested", `{"value":{"nested":[null,9007199254740993]}}`, ""},
		{"null-option", `{"value":null}`, ""},
		{"numeric-option", `{"value":42}`, ""},
		{"array-option", `{"value":["first","second"]}`, ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			c := c.with(t)
			var baseline valueObservation

			for _, mode := range []string{"direct", "profile", "additional", "native-additional"} {
				name := "value-" + test.name + "-" + mode
				features := map[string]any{}

				if mode == "direct" {
					features["./value"] = json.RawMessage(test.raw)
				}

				project := c.project(name, features)
				profile := c.profile(name, map[string]any{"./value": json.RawMessage(test.raw)})
				mounts := []string{"source=${localWorkspaceFolder}/mounted-data,target=/value-data,type=bind,readonly"}

				c.Write(name+" project/mounted-data/payload", []byte("synthetic runtime value data\n"), 0600)

				if mode == "profile" {
					c.JSON(name+" profile/devcontainer.json", map[string]any{
						"features": map[string]any{"./value": json.RawMessage(test.raw)}, "mounts": mounts,
					})
				} else {
					config := labtest.Decode[map[string]json.RawMessage](t, c.Read(name+" project/.devcontainer/devcontainer.json"))
					encodedMounts, err := json.Marshal(mounts)

					labtest.Must(t, err)
					config["mounts"] = encodedMounts
					c.JSON(name+" project/.devcontainer/devcontainer.json", config)
				}

				c.Copy(c.Path("value-sources/probe"), filepath.Join(project, ".devcontainer/value"))
				c.Copy(c.Path("value-sources/probe"), filepath.Join(profile, "value"))
				c.protect(name, project, profile, c.Path("settings"), c.Path("registry-auth.json"))
				selection := `{"./value":` + test.raw + `}`
				program := "devcontainer"
				options := []string{"--no-lockfile"}

				if mode == "native-additional" {
					options = append(options, "--additional-features", selection)
				} else if mode != "direct" {
					program = c.binary
					options = []string{"--overlay", profile}

					if mode == "additional" {
						options = []string{"--additional-features", selection, "--additional-features", selection}
					}
				}

				args := []string{"up", "--workspace-folder", project, "--docker-path", "podman",
					"--docker-compose-path", "/usr/bin/false", "--buildkit=never", "--mount-workspace-git-root=false",
					"--id-label", "devcontainer.local_folder=" + project,
					"--id-label", "devcorator.test-consumer=" + c.Owner}

				out, diagnostics, err := c.Command(labtest.Context(), name, program, append(args, options...)...)
				result := labtest.Decode[struct {
					Outcome     string `json:"outcome"`
					ContainerID string `json:"containerId"`
					Message     string `json:"message"`
				}](t, []byte(out))

				observation := valueObservation{Input: json.RawMessage(test.raw), Outcome: result.Outcome}

				if err != nil {
					var exit *exec.ExitError

					if !errors.As(err, &exit) {
						t.Fatalf("native execution did not return an exit status: %v", err)
					}

					observation.ExitCode = exit.ExitCode()
					observation.Message = result.Message
					c.Equal(result.Outcome, "error")

					if result.Message == "" {
						t.Fatal("native rejection omitted its cause")
					}

					c.Contains(diagnostics, result.Message)
					c.Contains(diagnostics, "devcontainer")
					c.Equal(strings.TrimSpace(c.Run(name+"-no-target", "podman", "ps", "-aq", "--no-trunc",
						"--filter", "label=devcontainer.local_folder="+project)), "")
				} else {
					c.Equal(result.Outcome, "success")
					c.Equal(len(result.ContainerID), 64)
					c.Target(name+"-independent", result.ContainerID, project)
					observation.Installed = c.Run(name+"-installed", "podman", "exec", result.ContainerID,
						"sh", "-c", "if [ -f /usr/local/share/native-feature-values ]; then cat /usr/local/share/native-feature-values; fi")
					c.Equal(c.Run(name+"-mounted-bytes", "podman", "exec", result.ContainerID,
						"cat", "/value-data/payload"), "synthetic runtime value data\n")
					mounted := labtest.Decode[[]struct {
						Source, Destination string
						RW                  bool
					}](t, []byte(c.Run(name+"-mounts", "podman", "inspect", "--format", "{{json .Mounts}}", result.ContainerID)))

					c.Equal(len(mounted), 2)
					found := false

					for _, mount := range mounted {
						if mount.Destination == "/value-data" {
							found = mount.Source == filepath.Join(project, "mounted-data") && !mount.RW
						}
					}

					c.Equal(found, true)
				}

				c.JSON(name+"-observation.json", observation)

				if test.installed != "" {
					c.Equal(observation.ExitCode, 0)
					c.Equal(observation.Installed, test.installed)
				}

				if mode == "direct" {
					baseline = observation
				} else if mode != "native-additional" {
					c.Equal(observation, baseline)
				}

				t.Logf("%s: native exit=%d outcome=%s installed=%q", name, observation.ExitCode, observation.Outcome, observation.Installed)
			}
		})
	}
}
