package nativecli_test

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/jonathan-tyler/devcorator/tests/internal/labtest"
)

// TestProjectNameProcessing needs no registry, Feature installation, or target startup.
// The admitted process, rather than this test, owns project-name validity.
func TestProjectNameProcessing(t *testing.T) {
	l := labtest.Open(t, filepath.Join(os.Getenv("FEATURE_OUTPUT"), "project-names"), os.Getenv("FEATURE_OWNER"))
	labtest.Must(t, os.Mkdir(l.Dir, 0700))
	l.ProtectRepository()
	c := &campaign{Lab: l, binary: l.Binary(""), image: labtest.Base}

	for _, directory := range []string{"tmp", "settings", "docker"} {
		labtest.Must(t, os.Mkdir(c.Path(directory), 0700))
	}

	c.Setenv("TMPDIR", c.Path("tmp"))
	c.Setenv("XDG_CONFIG_HOME", c.Path("settings"))
	c.Setenv("DOCKER_CONFIG", c.Path("docker"))
	c.Setenv("REGISTRY_AUTH_FILE", c.Path("registry-auth.json"))
	c.Write("registry-auth.json", []byte("{}\n"), 0600)
	pin, err := os.ReadFile(filepath.Join(c.Repo, "components/overlayprofiles/internal/core/devcontainer-cli-version.txt"))

	labtest.Must(t, err)
	c.Equal(strings.TrimSpace(c.Run("admitted-version", "devcontainer", "--version")), strings.TrimSpace(string(pin)))
	c.Equal(strings.TrimSpace(c.Run("rootless", "podman", "info", "--format", "{{.Host.Security.Rootless}}")), "true")
	containers := c.Run("containers-before", "podman", "ps", "-aq", "--no-trunc")
	images := c.Run("images-before", "podman", "images", "-aq", "--no-trunc")
	started := time.Now().UTC().Format(time.RFC3339Nano)

	t.Cleanup(func() {
		c.Equal(c.Run("containers-after", "podman", "ps", "-aq", "--no-trunc"), containers)
		c.Equal(c.Run("images-after", "podman", "images", "-aq", "--no-trunc"), images)
		events := c.Run("events", "podman", "events", "--since", started, "--until", time.Now().UTC().Format(time.RFC3339Nano), "--stream=false", "--format", "{{.Status}}")

		for _, event := range strings.Fields(events) {
			if event == "create" || event == "init" || event == "start" || event == "build" || event == "pull" {
				t.Fatalf("name processing caused an engine effect: %s", events)
			}
		}
	})

	for _, selection := range []string{"config", "override-config", "config-and-override"} {
		for _, name := range []struct {
			label, member string
		}{
			{"omitted", ""},
			{"string", `,"name":"  Usable name  "`},
			{"null", `,"name":null`},
			{"number", `,"name":42`},
			{"boolean", `,"name":false`},
			{"object", `,"name":{}`},
			{"array", `,"name":["label"]`},
			{"empty", `,"name":""`},
			{"blank", `,"name":" \t"`},
		} {
			t.Run(selection+"/"+name.label, func(t *testing.T) {
				child := c.with(t)
				root := selection + "-" + name.label
				config := root + "/selected/.devcontainer.json"
				workspace := child.Path(root + "/chosen workspace")
				definition := "{ // Native JSONC, including a trailing comma.\n\"image\":\"" + c.image + "\"" + name.member + `,"containerEnv":{"SELECTED_WORKSPACE":"${localWorkspaceFolder}"},}`

				child.Write(config, []byte(definition), 0600)
				child.JSON(root+"/selected/.devcontainer-lock.json", map[string]any{"features": map[string]any{}})
				child.JSON(root+"/profile/devcontainer.json", map[string]any{"name": "Explicit profile", "features": map[string]any{}})
				child.JSON(root+"/other/.devcontainer.json", map[string]any{"image": "must-not-select"})
				labtest.Must(t, os.Mkdir(workspace, 0700))
				options := []string{"--" + selection, child.Path(config)}

				if selection == "config-and-override" {
					child.Write(root+"/effective.json", []byte(definition), 0600)
					child.JSON(config, map[string]any{"image": "identity-only", "name": "must-not-select"})
					options = []string{"--config", child.Path(config), "--override-config", child.Path(root + "/effective.json")}
				}

				child.protect(root, child.Path(root), child.Path("settings"), child.Path("tmp"), child.Path("docker"), child.Path("registry-auth.json"))
				args := append([]string{"read-configuration", "--workspace-folder", workspace, "--docker-path", "podman", "--docker-compose-path", "/usr/bin/false"}, options...)
				native := child.nameOutcome(root+"-native", "devcontainer", args)
				wrapped := child.nameOutcome(root+"-wrapped", child.binary, append(args, "--overlay", child.Path(root+"/profile")))

				child.Equal(wrapped, native)
				child.Equal(strings.Contains(string(child.Read(root+"-wrapped.log")), "Select project configuration"), false)

				if native.Status == 0 {
					child.Equal(native.Image, c.image)
					child.Equal(native.Workspace, workspace)

					if name.label == "string" {
						child.Equal(native.Name, "  Usable name  ")
					}
				}
			})
		}
	}

	t.Run("Picker", c.projectNamePicker)
}

type nameObservation struct {
	Status    int
	Name      any
	Present   bool
	Image     any
	Workspace any
	Failure   string
}

func (c *campaign) nameOutcome(name, program string, args []string) nameObservation {
	out, diagnostics, err := c.Command(labtest.Context(), name, program, args...)
	observation := nameObservation{}

	if err != nil {
		var exit *exec.ExitError

		if !errors.As(err, &exit) || exit.ExitCode() < 1 {
			c.T.Fatalf("not a native process outcome: %v", err)
		}

		observation.Status = exit.ExitCode()
		observation.Failure = regexp.MustCompile(`(?m)(?:TypeError|Error):[^\r\n]+`).FindString(diagnostics)

		if observation.Failure == "" {
			c.T.Fatalf("native failure lacks a comparable diagnostic: inspect %s", c.Path(name+".log"))
		}
	} else {
		response := labtest.Decode[struct {
			Configuration map[string]any `json:"configuration"`
		}](c.T, []byte(out))

		observation.Name, observation.Present = response.Configuration["name"]
		observation.Image = response.Configuration["image"]
		environment, ok := response.Configuration["containerEnv"].(map[string]any)

		if !ok {
			c.T.Fatal("missing selected configuration environment")
		}

		observation.Workspace = environment["SELECTED_WORKSPACE"]
	}

	c.JSON(name+"-outcome.json", observation)
	c.T.Logf("%s: exit=%d name-present=%t name=%v failure=%q", name, observation.Status, observation.Present, observation.Name, observation.Failure)
	return observation
}

func (parent *campaign) projectNamePicker(t *testing.T) {
	for _, labels := range []struct {
		name, first, second, label string
	}{
		{"usable", `"same name"`, `"same name"`, "same name"},
		{"fallback", `null`, `42`, "shared workspace"},
		{"non-string", `{}`, `false`, "shared workspace"},
	} {
		t.Run(labels.name, func(t *testing.T) {
			c := parent.with(t)
			root := "picker-" + labels.name
			first := root + "/shared workspace/.devcontainer/first/devcontainer.json"
			second := root + "/shared workspace/.devcontainer/second/devcontainer.json"
			workspace := c.Path(root + "/shared workspace")

			for path, name := range map[string]string{first: labels.first, second: labels.second} {
				c.Write(path, []byte(fmt.Sprintf(`{"name":%s,"image":%q,"containerEnv":{"SELECTED_WORKSPACE":"${localWorkspaceFolder}"},"initializeCommand":["touch",%q]}`, name, c.image, c.Path(root+"-unexpected-hook"))), 0600)
			}

			profile := c.profile(root, map[string]any{})
			c.protect(root, c.Path(root), profile, c.Path("settings"), c.Path("tmp"))
			runner := c.with(t)
			runner.Lab.Repo = c.Path(root)
			args := []string{"read-configuration", "--pick", "--overlay", profile, "--docker-path", "podman", "--docker-compose-path", "/usr/bin/false"}
			out, transcript, err := runner.projectTerminal(root+"-select", args, "\x1b[B\r")
			nativeArgs := []string{"read-configuration", "--config", c.Path(second), "--workspace-folder", workspace, "--docker-path", "podman", "--docker-compose-path", "/usr/bin/false"}
			native, _, nativeErr := runner.Command(labtest.Context(), root+"-native", "devcontainer", nativeArgs...)

			c.Equal(err == nil, nativeErr == nil)

			if err == nil {
				selected := labtest.Decode[map[string]any](t, []byte(out))
				direct := labtest.Decode[map[string]any](t, []byte(native))
				selectedConfig := selected["configuration"].(map[string]any)
				directConfig := direct["configuration"].(map[string]any)

				c.Equal(selectedConfig["name"], directConfig["name"])
				c.Equal(selectedConfig["containerEnv"], map[string]any{"SELECTED_WORKSPACE": workspace})
				c.Equal(selectedConfig["image"], c.image)
			}

			c.Contains(transcript, labels.label)
			c.Contains(transcript, c.Path(first))
			c.Contains(transcript, c.Path(second))
			c.Contains(transcript, fmt.Sprintf("Selected project config %q", c.Path(second)))
			canceled, _, cancelErr := runner.projectTerminal(root+"-cancel", append([]string{"up"}, args[1:]...), "\x03")

			if cancelErr == nil {
				t.Fatal("terminal cancellation unexpectedly succeeded")
			}

			c.Equal(canceled, "")
			_, hookErr := os.Stat(c.Path(root + "-unexpected-hook"))

			c.Equal(os.IsNotExist(hookErr), true)
		})
	}
}
