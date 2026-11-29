package nativecli_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jonathan-tyler/devcorator/tests/internal/labtest"
)

func TestMain(m *testing.M) { labtest.Main(m) }

type campaign struct {
	*labtest.Lab
	binary string
	image  string
	root   string
}

func openCampaign(t *testing.T, directory string) *campaign {
	l := labtest.Open(t, filepath.Join(os.Getenv("FEATURE_OUTPUT"), directory), os.Getenv("FEATURE_OWNER"))
	labtest.Must(t, os.Mkdir(l.Dir, 0700))
	l.ProtectRepository()

	for _, name := range []string{"tmp", "settings", "docker"} {
		labtest.Must(t, os.Mkdir(l.Path(name), 0700))
	}

	l.Setenv("TMPDIR", l.Path("tmp"))
	l.Setenv("XDG_CONFIG_HOME", l.Path("settings"))
	l.Setenv("DOCKER_CONFIG", l.Path("docker"))
	l.Setenv("REGISTRY_AUTH_FILE", l.Path("registry-auth.json"))
	l.Write("registry-auth.json", []byte("{}\n"), 0600)
	c := &campaign{Lab: l, binary: l.Binary(""), image: "localhost/" + l.Owner + "-project:latest",
		root: os.Getenv("FEATURE_REGISTRY") + "/native-proof"}

	required, err := os.ReadFile(filepath.Join(l.Repo, "components/overlayprofiles/internal/core/devcontainer-cli-version.txt"))

	labtest.Must(t, err)
	l.Equal(strings.TrimSpace(l.Run("cli-version", "devcontainer", "--version")), strings.TrimSpace(string(required)))
	l.Run("engine-version", "podman", "version")
	l.Equal(strings.TrimSpace(l.Run("rootless", "podman", "info", "--format", "{{.Host.Security.Rootless}}")), "true")
	l.Run("base-build", "podman", "build", "--jobs=1", "--memory=512m", "--tag", c.image, "tests/profile-runtime/fixture")
	l.Run("base-identity", "podman", "image", "inspect", c.image)
	imagesBefore := strings.Fields(l.Run("images-before", "podman", "images", "--all", "--no-trunc", "--format", "{{.ID}}"))

	t.Cleanup(func() {
		ids := strings.Fields(l.Cleanup("podman", "ps", "-aq", "--no-trunc", "--filter", "label=devcorator.test-consumer="+l.Owner))

		for _, id := range ids {
			l.Cleanup("podman", "rm", "-f", id)
			l.Equal(l.Cleanup("podman", "ps", "-aq", "--no-trunc", "--filter", "id="+id), "")
			t.Logf("removed owned disposable target %s", id)
		}

		l.Cleanup("podman", "image", "untag", c.image)
	})

	sentinel := strings.TrimSpace(l.Run("sentinel-create", "podman", "run", "-d", "--name", l.Owner+"-sentinel",
		"--label", "devcorator.test-consumer="+l.Owner, "--memory=128m", "--pids-limit=64", c.image, "sleep", "infinity"))
	l.Run("sentinel-write", "podman", "exec", sentinel, "sh", "-c", "printf 'unrelated synthetic data\\n' > /tmp/sentinel")
	l.Run("sentinel-before", "podman", "inspect", sentinel)

	t.Cleanup(func() {
		l.Equal(strings.TrimSpace(l.Run("sentinel-data-after", "podman", "exec", sentinel, "cat", "/tmp/sentinel")), "unrelated synthetic data")
		l.Equal(strings.TrimSpace(l.Run("sentinel-state-after", "podman", "inspect", "--format", "{{.Id}} {{.State.Status}}", sentinel)), sentinel+" running")
		after := l.Run("images-after", "podman", "images", "--all", "--no-trunc", "--format", "{{.ID}}")

		for _, image := range imagesBefore {
			l.Contains(after, image)
		}
	})

	return c
}

func TestNativeCLI(t *testing.T) {
	c := openCampaign(t, "native-cli")

	t.Run("NativeReferences", c.nativeReferences)
	t.Run("FeatureValues", c.featureValues)
	published := false

	for _, scenario := range []struct {
		name string
		run  func(*testing.T)
	}{
		{"Reuse", c.reuse},
		{"CommandEffects", c.commandEffects},
		{"MonorepoParentBuilds", c.monorepoParentBuilds},
		{"ProjectConfigurations", c.projectConfigurations},
		{"ProjectDiscovery", c.projectDiscovery},
		{"Forwarding", c.forwarding},
		{"Settings", c.settings},
		{"AdditionalFeatures", c.additional},
		{"NativeGraph", c.graph},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			// Local value probes need no registry; publish only for a selected consumer.
			if !published {
				c.with(t).publishMarkers()
				published = true
			}

			scenario.run(t)
		})
	}
}

func (c *campaign) with(t *testing.T) *campaign {
	child := *c
	child.Lab = c.Lab.With(t)
	return &child
}

func (c *campaign) project(name string, features map[string]any) string {
	project := c.Path(name + " project")
	c.JSON(name+" project/.devcontainer/devcontainer.json", map[string]any{
		"name": "Synthetic native CLI proof", "image": c.image,
		"workspaceFolder": project, "workspaceMount": "source=" + project + ",target=" + project + ",type=bind",
		"containerUser": "nonroot", "remoteUser": "nonroot", "updateRemoteUserUID": false,
		"runArgs":  []string{"--name=" + c.Owner + "-" + name, "--cpus=1", "--memory=512m", "--pids-limit=128", "--security-opt=label=disable"},
		"features": features,
	})

	c.JSON(name+" project/.devcontainer/devcontainer-lock.json", map[string]any{"features": map[string]any{}})
	c.Write(name+" project/data-sentinel", []byte("preserve source workspace data\n"), 0600)
	return project
}

func (c *campaign) profile(name string, features map[string]any) string {
	c.JSON(name+" profile/devcontainer.json", map[string]any{"name": "Synthetic explicit profile", "features": features})
	return c.Path(name + " profile")
}

func (c *campaign) protect(name string, paths ...string) {
	before := c.Snapshot(paths...)
	c.JSON(name+"-sources-before.json", before)
	c.T.Cleanup(func() {
		after := c.Snapshot(paths...)
		c.JSON(name+"-sources-after.json", after)
		c.Equal(after, before)
	})
}

func (c *campaign) start(name, program, project string, options ...string) string {
	args := []string{"up", "--workspace-folder", project, "--docker-path", "podman", "--docker-compose-path", "/usr/bin/false",
		"--id-label", "devcontainer.local_folder=" + project, "--id-label", "devcorator.test-consumer=" + c.Owner,
		"--buildkit=never", "--mount-workspace-git-root=false"}

	args = append(args, options...)

	if program == "devcontainer" {
		// The direct baseline is native authoring; only automatic overlays promise preservation.
		args = append(args, "--no-lockfile")
	}

	result := labtest.Decode[struct {
		Outcome     string `json:"outcome"`
		ContainerID string `json:"containerId"`
	}](c.T, []byte(c.Run(name, program, args...)))

	c.Equal(result.Outcome, "success")
	c.Equal(len(result.ContainerID), 64)
	c.Target(name+"-independent", result.ContainerID, project)
	c.Equal(strings.TrimSpace(c.Run(name+"-state", "podman", "inspect", "--format", "{{.Id}} {{.State.Status}}", result.ContainerID)), result.ContainerID+" running")
	c.T.Logf("%s exact target=%s", name, result.ContainerID)
	return result.ContainerID
}

func (c *campaign) markers(name, id string) []string {
	return strings.Fields(c.Run(name+"-installed", "podman", "exec", id, "cat", "/usr/local/share/native-feature-markers"))
}
