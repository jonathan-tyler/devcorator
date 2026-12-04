package profileruntime_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jonathan-tyler/devcorator/tests/internal/labtest"
)

func TestMain(m *testing.M) { labtest.Main(m) }

func TestLocalProfileRuntime(t *testing.T) {
	l := labtest.Open(t, os.Getenv("OVERLAY_PROFILE_PROOF_DIR"), os.Getenv("TEST_RUN_PREFIX")+"-local")

	labtest.Must(t, os.Mkdir(l.Dir, 0700))

	t.Cleanup(func() { l.RemoveTrees("target-project", "overlay-profiles", "greeting-source", "tmp") })
	l.ProtectRepository()
	l.CheckCLIVersion()

	binary := l.Binary(os.Getenv("OVERLAY_PROFILE_BINARY"))
	project := l.Path("target-project")
	profile := l.Path("overlay-profiles/agent")
	image := "localhost/" + l.Owner + "-project:latest"

	l.Setenv("OVERLAY_PROFILE_IMAGE", image)
	l.Setenv("OVERLAY_PROFILE_SUBJECT_NAME", l.Owner+"-subject")
	l.Setenv("TMPDIR", l.Path("tmp"))
	l.Setenv("XDG_CONFIG_HOME", l.Path("settings"))
	l.Setenv("REGISTRY_AUTH_FILE", l.Path("registry-auth.json"))
	l.Setenv("DOCKER_CONFIG", l.Path("docker"))

	for _, name := range []string{"tmp", "settings", "docker"} {
		labtest.Must(t, os.Mkdir(l.Path(name), 0700))
	}

	l.Write("registry-auth.json", []byte("{}\n"), 0600)
	l.Copy(filepath.Join(l.Repo, "tests/profile-runtime/fixture/target-project"), project)
	l.Copy(filepath.Join(l.Repo, "tests/profile-runtime/fixture/overlay-profiles/agent"), profile)

	const publishedMessage = "Hello from the changed revision.\n"
	published := os.Getenv("DEV_TEST_PUBLISH_GREETING") == "1"

	if published {
		registry := os.Getenv("FEATURE_REGISTRY")

		if registry == "" {
			t.Fatal("published greeting requires an isolated fixture registry")
		}

		source := l.Path("greeting-source")
		publishedGreeting := registry + "/local-profile/greeting:1"

		l.Copy(filepath.Join(l.Repo, "tests/publication/feature"), source)
		l.Write("greeting-source/message.txt", []byte(publishedMessage), 0600)
		l.Publish("local-greeting", source, "local-profile")
		l.Write("target-project/.devcontainer/expect-published-greeting", []byte(publishedMessage), 0600)
		l.JSON("overlay-profiles/agent/devcontainer.json", map[string]any{
			"name": "Synthetic local and published profile",
			"features": map[string]any{
				publishedGreeting: map[string]any{},
				"./proof":         map[string]any{"message": "selected-option"},
				"./after-proof":   map[string]any{},
			},
		})
	}

	l.Run("build", "podman", "build", "--jobs=1", "--memory=512m", "--tag", image, "tests/profile-runtime/fixture")

	t.Cleanup(func() { l.ProfileCleanup(project, image) })

	sources := []string{filepath.Join(project, ".devcontainer"), profile}
	before := l.Snapshot(sources...)

	l.JSON("sources.before.json", before)

	t.Cleanup(func() { l.Equal(l.Snapshot(sources...), before) })

	t.Run("UnavailableEngine", func(t *testing.T) {
		probe := *l
		probe.T = t
		probe.Setenv("CONTAINER_HOST", "unix://"+l.Path("absent.sock"))
		probe.Reject("missing-engine", "accessible rootless linux/amd64 Podman engine", binary, "up", "--workspace-folder", project,
			"--config", filepath.Join(project, ".devcontainer/devcontainer.json"), "--overlay", profile)
	})

	fresh := l.Up(binary, "fresh", project, profile)
	l.Equal(fresh.Reused, false)
	l.Target("fresh", fresh.ContainerID, project)

	events, err := os.ReadFile(filepath.Join(project, "events.log"))

	labtest.Must(t, err)
	l.Contains(string(events), fmt.Sprintf("initialize|development-lab-cli|%d|/home/nonroot|%s", os.Getuid(), project))
	l.Equal(strings.TrimSpace(l.Run("local-payload", "podman", "exec", fresh.ContainerID, "cat", "/usr/local/share/profile-proof.txt")), "selected-option:synthetic profile resource")
	l.Equal(strings.TrimSpace(l.Run("local-install-order", "podman", "exec", fresh.ContainerID, "cat", "/usr/local/share/profile-install-order.txt")), "proof\nafter-proof")

	if published {
		l.Equal(l.Run("oci-payload", "podman", "exec", fresh.ContainerID, "cat", "/usr/local/share/devcorator-publication/message.txt"), publishedMessage)
	} else {
		l.Contains(l.Run("oci-payload", "podman", "exec", fresh.ContainerID, "hello"), "profile-oci-proof, nonroot!")
	}

	l.Run("stop", "podman", "stop", fresh.ContainerID)
	restart := l.Up(binary, "restart", project, profile)
	l.Equal(restart.ContainerID, fresh.ContainerID)
	l.Equal(restart.Reused, true)
}
