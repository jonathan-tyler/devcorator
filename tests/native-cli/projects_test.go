package nativecli_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jonathan-tyler/devcorator/tests/internal/labtest"
)

type projectFixture struct {
	project string
	config  string
	work    string
}

func (c *campaign) pathFixture(name, layout string, build bool) projectFixture {
	root := name + " caller with spaces"
	project := filepath.Join(root, "nested project")
	config := filepath.Join(project, layout)
	work := "/workspaces/project with spaces"
	definition := map[string]any{
		"name": "same display name", "image": c.image,
		"workspaceFolder": work,
		"workspaceMount":  "source=${localWorkspaceFolder},target=" + work + ",type=bind",
		"containerUser":   "nonroot", "remoteUser": "nonroot", "updateRemoteUserUID": false,
		"containerEnv":      map[string]string{"PROJECT_SOURCE": "${localWorkspaceFolder}"},
		"runArgs":           []string{"--cpus=1", "--memory=512m", "--pids-limit=128", "--security-opt=label=disable"},
		"initializeCommand": []string{"sh", "./prepare.sh", c.Path(name + "-initialize.txt")},
		"postCreateCommand": []string{"sh", "./scripts/observe.sh"},
	}

	c.Write(project+"/prepare.sh", []byte("#!/bin/sh\nset -eu\nprintf '%s\\n' \"$(pwd)\" \"$(id -un)\" > \"$1\"\n"), 0644)
	c.Write(project+"/scripts/observe.sh", []byte("#!/bin/sh\nset -eu\nprintf '%s\\n' \"$(pwd)\" \"$(id -un)\" \"$PROJECT_SOURCE\" > /tmp/project-hook.txt\n"), 0644)
	c.Write(project+"/resource.txt", []byte("workspace resource bytes\n"), 0644)

	if build {
		delete(definition, "image")

		context := filepath.Join(root, "parent build inputs")
		containerfile := filepath.Join(filepath.Dir(config), "Containerfile")

		definition["build"] = map[string]any{"context": relative(c.T, filepath.Dir(c.Path(config)), c.Path(context)), "dockerfile": "Containerfile"}
		c.Write(context+"/payload.txt", []byte("parent context bytes, not caller or config bytes\n"), 0644)
		c.Write(containerfile, []byte(fmt.Sprintf("FROM %s\nUSER 0\nCOPY payload.txt /usr/local/share/project-payload.txt\nUSER nonroot\n", c.image)), 0644)
	}

	c.JSON(config, definition)
	lock := "devcontainer-lock.json"

	if filepath.Base(layout) == ".devcontainer.json" {
		lock = ".devcontainer-lock.json"
	}

	c.JSON(filepath.Join(filepath.Dir(config), lock), map[string]any{"features": map[string]any{}})
	return projectFixture{project: c.Path(project), config: c.Path(config), work: work}
}

func (parent *campaign) projectConfigurations(t *testing.T) {
	for _, scenario := range []struct {
		name   string
		layout string
		build  bool
	}{
		{"root", ".devcontainer.json", false},
		{"conventional", ".devcontainer/devcontainer.json", false},
		{"named", ".devcontainer/first choice/devcontainer.json", false},
		{"nested-build", ".devcontainer/devcontainer.json", true},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			c := parent.with(t)
			var observations []map[string]any

			for _, mode := range []string{"native", "wrapped"} {
				name := scenario.name + "-" + mode
				fixture := c.pathFixture(name, scenario.layout, scenario.build)
				caller := filepath.Dir(fixture.project)
				program := "devcontainer"
				features := map[string]any{c.ref("extra"): map[string]any{}}
				profile := c.profile(name, features)
				options := []string{"--config", fixture.config, "--workspace-folder", fixture.project, "--additional-features", `{"` + c.ref("extra") + `":{}}`}

				if scenario.name == "named" {
					c.JSON(filepath.Join(name+" caller with spaces", "nested project/.devcontainer/second choice/devcontainer.json"), map[string]any{"name": "same display name", "image": c.image})
				}

				if mode == "wrapped" {
					program = c.binary
					options = []string{"--profile", relative(t, caller, profile)}

					if scenario.name == "named" {
						options = append(options, "--config", relative(t, caller, fixture.config))
					}
				}

				c.protect(name, caller, profile)
				runner := c.with(t)
				runner.Lab.Repo = caller
				read := append([]string{"read-configuration", "--docker-path", "podman", "--docker-compose-path", "/usr/bin/false"}, options...)
				out, diagnostics, err := runner.Command(labtest.Context(), name+"-read", program, read...)

				labtest.Must(t, err)
				configuration := labtest.Decode[struct {
					Configuration map[string]any `json:"configuration"`
				}](t, []byte(out))

				c.Equal(configuration.Configuration["workspaceFolder"], fixture.work)
				c.Equal(configuration.Configuration["remoteUser"], "nonroot")

				if mode == "wrapped" {
					c.Contains(diagnostics, fixture.config)
					c.Contains(diagnostics, fixture.project)
				} else {
					// Inspection has no lockfile flag; native authoring operations do.
					options = append(options, "--no-lockfile")
				}

				build := append([]string{"build", "--docker-path", "podman", "--docker-compose-path", "/usr/bin/false", "--buildkit=never"}, options...)
				built := labtest.Decode[map[string]any](t, []byte(runner.Run(name+"-build", program, build...)))

				c.Equal(built["outcome"], "success")
				up := []string{"up", "--docker-path", "podman", "--docker-compose-path", "/usr/bin/false", "--buildkit=never", "--mount-workspace-git-root=false",
					"--id-label", "devcontainer.local_folder=" + fixture.project, "--id-label", "devcorator.test-consumer=" + c.Owner}

				up = append(up, options...)
				result := labtest.Decode[struct {
					Outcome     string `json:"outcome"`
					ContainerID string `json:"containerId"`
				}](t, []byte(runner.Run(name+"-up", program, up...)))

				c.Equal(result.Outcome, "success")
				c.Equal(len(result.ContainerID), 64)
				c.Run(name+"-inspect", "podman", "inspect", result.ContainerID)

				markers := c.markers(name, result.ContainerID)
				resource := strings.TrimSpace(c.Run(name+"-resource", "podman", "exec", result.ContainerID, "cat", fixture.work+"/resource.txt"))
				identity := strings.TrimSpace(c.Run(name+"-identity", "devcontainer", "exec", "--container-id", result.ContainerID,
					"--workspace-folder", fixture.project, "--config", fixture.config, "--docker-path", "podman", "--docker-compose-path", "/usr/bin/false", "sh", "-c", "id -un; pwd"))

				c.Equal(markers, []string{"extra:default"})
				c.Equal(resource, "workspace resource bytes")
				c.Equal(identity, "nonroot\n"+fixture.work)
				c.Equal(strings.TrimSpace(c.Run(name+"-hook", "podman", "exec", result.ContainerID, "cat", "/tmp/project-hook.txt")), fixture.work+"\nnonroot\n"+fixture.project)
				c.Equal(strings.TrimSpace(string(c.Read(name+"-initialize.txt"))), fixture.project+"\nnonroot")

				mounts := c.Run(name+"-mounts", "podman", "inspect", "--format", "{{json .Mounts}}", result.ContainerID)

				c.Equal(strings.Contains(mounts, "podman.sock"), false)

				observation := map[string]any{"identity": identity, "resource": resource, "markers": markers}

				if scenario.build {
					payload := strings.TrimSpace(c.Run(name+"-payload", "podman", "exec", result.ContainerID, "cat", "/usr/local/share/project-payload.txt"))

					c.Equal(payload, "parent context bytes, not caller or config bytes")
					observation["payload"] = payload
				}

				observations = append(observations, observation)
				c.Run(name+"-remove", "podman", "rm", "-f", result.ContainerID)
				c.Equal(strings.TrimSpace(c.Run(name+"-removed", "podman", "ps", "-aq", "--no-trunc", "--filter", "id="+result.ContainerID)), "")
			}

			parent.Equal(observations[0], observations[1])
		})
	}
}

func (parent *campaign) projectDiscovery(t *testing.T) {
	c := parent.with(t)
	profile := c.profile("discovery", map[string]any{})
	root := "discovery caller with spaces"
	c.Write(root+"/.gitignore", []byte(".hidden/\n"), 0600)
	c.JSON(root+"/.hidden/project/.devcontainer.json", map[string]any{"name": "hidden choice", "image": c.image,
		"initializeCommand": []string{"touch", c.Path("unexpected-discovery-hook")}})
	c.Write(root+"/bad/.devcontainer.json", []byte("{malformed"), 0600)
	c.JSON(root+"/.git/metadata/.devcontainer.json", map[string]any{"image": "must-not-read"})
	c.JSON("symlink outside/.devcontainer.json", map[string]any{"image": "must-not-follow"})
	c.protect("discovery-inputs", c.Path(root+"/.hidden"), c.Path(root+"/bad"), c.Path(root+"/.git"), c.Path("symlink outside"), profile)
	labtest.Must(t, os.Symlink(c.Path("symlink outside"), c.Path(root+"/linked")))
	c.T.Cleanup(func() { labtest.Must(t, os.Remove(c.Path(root+"/linked"))) })
	runner := c.with(t)
	runner.Lab.Repo = c.Path(root)
	args := []string{"read-configuration", "--profile", profile, "--docker-path", "podman", "--docker-compose-path", "/usr/bin/false"}
	pickArgs := append(append([]string{}, args...), "--pick")
	before := c.Run("discovery-containers-before", "podman", "ps", "-aq", "--no-trunc")
	images := c.Run("discovery-images-before", "podman", "images", "-aq", "--no-trunc")
	settings := c.Snapshot(c.Path("settings"))
	started := time.Now().UTC().Format(time.RFC3339Nano)
	out, diagnostics, err := runner.projectTerminal("discovery-hidden", pickArgs, "")

	labtest.Must(t, err)
	c.Contains(out, c.image)
	c.Contains(diagnostics, c.Path(root+"/.hidden/project/.devcontainer.json"))
	c.Contains(diagnostics, "ignored project candidate")
	c.JSON(root+"/second/.devcontainer.json", map[string]any{"name": "hidden choice", "image": c.image})
	runner.Reject("discovery-nonterminal", "terminal", c.binary, pickArgs...)
	c.JSON("empty discovery/profile/devcontainer.json", map[string]any{"features": map[string]any{}})
	empty := c.with(t)
	empty.Lab.Repo = c.Path("empty discovery")
	_, emptyDiagnostics, emptyErr := empty.projectTerminal("discovery-zero", pickArgs, "")

	c.Equal(emptyErr != nil, true)
	c.Contains(emptyDiagnostics, "no eligible project configuration")
	runner.Reject("discovery-invalid", "expected a JSONC object", c.binary, append(args, "--config", "bad/.devcontainer.json")...)
	c.JSON(root+"/compose/.devcontainer.json", map[string]any{"dockerComposeFile": "compose.yml", "service": "app"})
	runner.Reject("discovery-compose", "Compose", c.binary, append(args, "--config", "compose/.devcontainer.json")...)
	override := runner.Run("discovery-explicit", c.binary, append(args, "--config", "second/.devcontainer.json", "--workspace-folder", ".hidden/project")...)

	c.Contains(override, "source="+c.Path(root+"/.hidden/project"))
	c.JSON(root+"/custom/config.json", map[string]any{"image": c.image})
	c.protect("discovery-explicit-inputs", c.Path(root+"/second"), c.Path(root+"/compose"), c.Path(root+"/custom"))
	runner.Reject("discovery-nonstandard", "requires --workspace-folder", c.binary, append(args, "--config", "custom/config.json")...)
	nonstandard := runner.Run("discovery-nonstandard-explicit", c.binary, append(args, "--config", "custom/config.json", "--workspace-folder", "second")...)

	c.Contains(nonstandard, "source="+c.Path(root+"/second"))
	native := runner.Run("discovery-native-explicit", c.binary, "read-configuration", "--config", "second/.devcontainer.json", "--workspace-folder", "second", "--docker-path", "podman", "--docker-compose-path", "/usr/bin/false")

	c.Contains(native, c.image)
	selected, transcript, selectionErr := runner.projectTerminal("discovery-picker", pickArgs, "\x1b[B\r")

	labtest.Must(t, selectionErr)
	c.Contains(selected, c.Path(root+"/second"))
	c.Contains(transcript, c.Path(root+"/.hidden/project/.devcontainer.json"))
	c.Contains(transcript, c.Path(root+"/second/.devcontainer.json"))
	c.Equal(strings.Contains(selected, "Select project"), false)
	canceled, _, cancelErr := runner.projectTerminal("discovery-cancel", append([]string{"up"}, pickArgs[1:]...), "\x03")

	if cancelErr == nil {
		t.Fatal("terminal cancellation unexpectedly succeeded")
	}

	c.Equal(canceled, "")
	c.Equal(c.Run("discovery-containers-after", "podman", "ps", "-aq", "--no-trunc"), before)
	c.Equal(c.Run("discovery-images-after", "podman", "images", "-aq", "--no-trunc"), images)
	c.Equal(c.Snapshot(c.Path("settings")), settings)
	events := c.Run("discovery-events", "podman", "events", "--since", started, "--until", time.Now().UTC().Format(time.RFC3339Nano), "--stream=false", "--format", "{{.Status}}")

	for _, event := range strings.Fields(events) {
		if event == "create" || event == "init" || event == "start" || event == "build" || event == "pull" {
			t.Fatalf("discovery/selection caused an engine effect: %s", events)
		}
	}

	_, err = os.Stat(c.Path("unexpected-discovery-hook"))
	c.Equal(os.IsNotExist(err), true)
}
