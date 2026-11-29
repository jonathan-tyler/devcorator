package nativecli_test

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jonathan-tyler/devcorator/tests/internal/labtest"
)

func (c *campaign) monorepoFixture(name, layout, context, dockerfile, lock string) projectFixture {
	caller := name + " caller with spaces"
	parent := filepath.Join(caller, "monorepo")
	child := filepath.Join(parent, "child")
	config := filepath.Join(child, layout)
	work := "/workspaces/monorepo-child"
	definition := map[string]any{
		"name":            "Synthetic monorepo child",
		"build":           map[string]any{"context": context, "dockerfile": dockerfile},
		"workspaceFolder": work,
		"workspaceMount":  "source=${localWorkspaceFolder},target=" + work + ",type=bind",
		"containerUser":   "nonroot", "remoteUser": "nonroot", "updateRemoteUserUID": false,
		"containerEnv":      map[string]string{"PROJECT_SOURCE": "${localWorkspaceFolder}"},
		"runArgs":           []string{"--name=" + c.Owner + "-" + name, "--cpus=1", "--memory=512m", "--pids-limit=128", "--security-opt=label=disable"},
		"initializeCommand": []string{"sh", "./prepare.sh", c.Path(name + "-initialize.txt")},
		"postCreateCommand": []string{"sh", "./scripts/observe.sh"},
	}

	// Competing bases are valid build inputs too, so a wrong base cannot pass on exit status alone.
	for _, base := range []struct{ path, identity string }{
		{caller, "caller decoy"}, {parent, "parent file decoy"},
		{child, "child context decoy"}, {filepath.Join(child, ".devcontainer"), "config decoy"},
	} {
		c.Write(base.path+"/shared/payload", []byte(base.identity+"\n"), 0644)
		c.Write(base.path+"/child/build-content", []byte(base.identity+"\n"), 0644)
		c.Write(base.path+"/resource.txt", []byte(base.identity+"\n"), 0644)
		c.Write(base.path+"/Containerfile", []byte(fmt.Sprintf("FROM %s\nLABEL monorepo.build=%q\n", c.image, base.identity)), 0644)
	}

	c.Write(parent+"/shared/payload", []byte("intended shared parent bytes\n"), 0644)
	c.Write(child+"/build-content", []byte("intended child build content\n"), 0644)
	c.Write(child+"/resource.txt", []byte("intended child hook resource\n"), 0644)
	c.Write(child+"/Containerfile", []byte(fmt.Sprintf(`FROM %s AS project-inputs
USER 0
COPY shared/payload /usr/local/share/parent-payload
COPY child/build-content /usr/local/share/child-content
FROM project-inputs AS project-final
LABEL monorepo.build="child-final"
RUN printf 'final child stage\n' > /usr/local/share/child-final
USER nonroot
`, c.image)), 0644)
	c.Copy(filepath.Join(c.Repo, "tests/native-cli/fixture/monorepo"), c.Path(child))
	c.JSON(config, definition)
	c.JSON(filepath.Join(child, lock), map[string]any{"features": map[string]any{}})
	c.JSON(caller+"/.devcontainer.json", map[string]any{"image": "caller-config-decoy"})
	return projectFixture{project: c.Path(child), config: c.Path(config), work: work}
}

func (parent *campaign) monorepoParentBuilds(t *testing.T) {
	marker := labtest.Decode[labtest.Manifest](t, []byte(parent.Run("monorepo-marker-manifest", "devcontainer", "features", "info", "manifest", parent.ref("extra"), "--output-format", "json")))

	parent.Contains(marker.CanonicalID, "@sha256:")

	for _, layout := range []struct{ name, config, context, dockerfile, lock string }{
		{"flat", ".devcontainer.json", "..", "Containerfile", ".devcontainer-lock.json"},
		{"directory", ".devcontainer/devcontainer.json", "../..", "../Containerfile", ".devcontainer/devcontainer-lock.json"},
	} {
		t.Run(layout.name, func(t *testing.T) {
			c := parent.with(t)
			var observations []map[string]string
			var targets []string

			for _, mode := range []string{"native", "wrapped"} {
				name := "monorepo-" + layout.name + "-" + mode
				fixture := c.monorepoFixture(name, layout.config, layout.context, layout.dockerfile, layout.lock)
				context := filepath.Dir(fixture.project)
				caller := filepath.Dir(context)
				profile := c.profile(name, map[string]any{marker.CanonicalID: map[string]any{}})
				runner := c.with(t)

				runner.Lab.Repo = caller
				c.protect(name, caller, profile, c.Path("settings"))
				c.JSON(name+"-paths.json", map[string]string{
					"caller": caller, "config": fixture.config, "project": fixture.project,
					"context": context, "containerfile": filepath.Join(fixture.project, "Containerfile"),
					"container": fixture.work, "profile": profile, "feature": marker.CanonicalID,
				})

				c.Equal(strings.TrimSpace(c.Run(name+"-initial", "podman", "ps", "-aq", "--no-trunc", "--filter", "name=^"+c.Owner+"-"+name+"$")), "")
				c.Equal(strings.TrimSpace(c.Run(name+"-initial-workspace", "podman", "ps", "-aq", "--no-trunc", "--filter", "label=devcontainer.local_folder="+fixture.project)), "")

				program := "devcontainer"
				args := []string{"up", "--workspace-folder", relative(t, caller, fixture.project), "--config", relative(t, caller, fixture.config),
					"--docker-path", "podman", "--docker-compose-path", "/usr/bin/false", "--buildkit=never", "--mount-workspace-git-root=false",
					"--id-label", "devcontainer.local_folder=" + fixture.project, "--id-label", "devcorator.test-consumer=" + c.Owner}

				if mode == "wrapped" {
					program = c.binary
					args = append(args, "--overlay", relative(t, caller, profile))
				} else {
					args = append(args, "--no-lockfile")
				}

				result := labtest.Decode[struct{ Outcome, ContainerID string }](t, []byte(runner.Run(name+"-up", program, args...)))

				c.Equal(result.Outcome, "success")
				c.Equal(len(result.ContainerID), 64)

				for _, previous := range targets {
					if previous == result.ContainerID {
						t.Fatalf("fresh monorepo build reused target %s", previous)
					}
				}

				targets = append(targets, result.ContainerID)
				containers := labtest.Decode[[]labtest.Container](t, []byte(c.Run(name+"-inspect", "podman", "inspect", result.ContainerID)))

				c.Equal(len(containers), 1)

				container := containers[0]

				c.Equal(container.ID, result.ContainerID)
				c.Equal(container.Config.User, "nonroot")
				c.Equal(container.Config.Labels["monorepo.build"], "child-final")
				c.Equal(container.Config.Labels["devcontainer.local_folder"], fixture.project)
				c.Equal(container.Config.Labels["devcorator.test-consumer"], c.Owner)
				// Explicit native lookup labels must not gain a profile identity axis.
				c.Equal(container.Config.Labels["devcorator.overlay_profile_folder"], "")
				c.Equal(strings.TrimSpace(c.Run(name+"-state", "podman", "inspect", "--format", "{{.Id}} {{.State.Status}}", result.ContainerID)), result.ContainerID+" running")
				c.Run(name+"-image", "podman", "image", "inspect", container.Image)

				mounted := false

				for _, mount := range container.Mounts {
					mounted = mounted || mount.Source == fixture.project && mount.Destination == fixture.work
				}

				c.Equal(mounted, true)
				// Every permitted target mount must be the original project, never the engine socket.
				c.Equal(len(container.Mounts), 1)

				observed := map[string]string{}

				for _, file := range []struct{ name, path, want string }{
					{"parent", "/usr/local/share/parent-payload", "intended shared parent bytes\n"},
					{"child", "/usr/local/share/child-content", "intended child build content\n"},
					{"final", "/usr/local/share/child-final", "final child stage\n"},
					{"resource", fixture.work + "/resource.txt", "intended child hook resource\n"},
				} {
					observed[file.name] = c.Run(name+"-"+file.name, "podman", "exec", result.ContainerID, "cat", file.path)
					c.Equal(observed[file.name], file.want)
				}

				// Exec needs a remote shell to observe the declared cwd and runtime account together.
				observed["identity"] = strings.TrimSpace(c.Run(name+"-identity", "devcontainer", "exec", "--container-id", result.ContainerID,
					"--workspace-folder", fixture.project, "--config", fixture.config, "--docker-path", "podman", "--docker-compose-path", "/usr/bin/false", "sh", "-c", "set -eu; id -un; pwd"))

				c.Equal(observed["identity"], "nonroot\n"+fixture.work)
				c.Equal(c.Run(name+"-hook", "podman", "exec", result.ContainerID, "cat", "/tmp/monorepo-hook.txt"),
					"selected child hook\n"+fixture.work+"\nnonroot\n"+fixture.project+"\nintended child hook resource\n")
				c.Equal(string(c.Read(name+"-initialize.txt")), fixture.project+"\nnonroot\nintended child hook resource\n")

				if mode == "wrapped" {
					c.Equal(c.markers(name, result.ContainerID), []string{"extra:default"})
				} else {
					c.Run(name+"-no-overlay", "podman", "exec", result.ContainerID, "test", "!", "-e", "/usr/local/share/native-feature-markers")
				}

				c.JSON(name+"-observed.json", observed)
				t.Logf("%s target=%s image=%s config=%s context=%s child-file=%s profile=%s marker=%s user=nonroot cwd=%s parent/child/final/resource/hook assertions passed",
					name, result.ContainerID, container.Image, fixture.config, context, filepath.Join(fixture.project, "Containerfile"), profile, marker.CanonicalID, fixture.work)
				observations = append(observations, observed)
				c.Run(name+"-remove", "podman", "rm", "-f", result.ContainerID)
				c.Equal(strings.TrimSpace(c.Run(name+"-removed", "podman", "ps", "-aq", "--no-trunc", "--filter", "id="+result.ContainerID)), "")
			}

			c.Equal(observations[0], observations[1])
		})
	}
}
