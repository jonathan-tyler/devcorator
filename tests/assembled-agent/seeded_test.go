package assembledagent_test

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/jonathan-tyler/devcorator/tests/internal/labtest"
)

// TestSeededLocalAgent exercises an explicitly supplied seed without publication or auth.
func TestSeededLocalAgent(t *testing.T) {
	l := labtest.Open(t, os.Getenv("FEATURE_OUTPUT"), os.Getenv("FEATURE_OWNER"))
	seed, config := os.Getenv("AGENT_SEED_SOURCE"), os.Getenv("AGENT_CONFIG_ROOT")

	for _, path := range []string{seed, config} {
		if !filepath.IsAbs(path) || !strings.HasPrefix(path, filepath.Join(l.Repo, "tests/output")+"/") {
			t.Fatal("supply explicit synthetic seed and configuration directories under tests/output")
		}
	}

	l.ProtectRepository()
	seedBefore := l.Snapshot(seed)
	l.JSON("seed.before.json", seedBefore)
	t.Cleanup(func() { l.Equal(l.Snapshot(seed), seedBefore) })
	l.Run("seed", "bash", filepath.Join(seed, "setup.sh"), config)
	l.Run("seed-repeat", "bash", filepath.Join(seed, "setup.sh"), config)
	profile := filepath.Join(config, "overlay-profiles/agent")
	configBefore := l.Snapshot(config)
	l.JSON("configuration.before.json", configBefore)
	t.Cleanup(func() { l.Equal(l.Snapshot(config), configBefore) })
	l.Equal(string(mustRead(t, filepath.Join(config, "config.jsonc"))), "{}\n")
	profileSnapshot := l.Snapshot(profile)

	for path, digest := range seedBefore {
		relative, err := filepath.Rel(seed, path)

		labtest.Must(t, err)

		if relative != "setup.sh" {
			l.Equal(profileSnapshot[filepath.Join(profile, relative)], digest)
		}
	}

	l.Run("lab-unoverlaid-before", "bash", "-euc", `test ! -e /home/nonroot/.vimrc; test ! -e /home/nonroot/.config/devcorator/agent.conf; ! command -v opencode`)
	l.Equal(strings.TrimSpace(l.Run("engine", "podman", "info", "--format", "{{.Host.Security.Rootless}} {{.Host.Arch}}")), "true amd64")
	project := l.Path("target-project")
	image := "localhost/" + l.Owner + "-project:latest"
	l.Setenv("OVERLAY_PROFILE_IMAGE", image)
	l.Setenv("OVERLAY_PROFILE_SUBJECT_NAME", l.Owner+"-target")
	l.Setenv("TMPDIR", l.Path("tmp"))
	labtest.Must(t, os.MkdirAll(l.Path("tmp"), 0700))
	l.Copy(filepath.Join(l.Repo, "tests/profile-runtime/fixture/target-project"), project)
	l.Copy(filepath.Join(l.Repo, "tests/assembled-agent/event.sh"), filepath.Join(project, ".devcontainer/event.sh"))
	l.Copy(filepath.Join(l.Repo, "tests/assembled-agent/seeded-functional.sh"), filepath.Join(project, "functional.sh"))
	projectDefinition := "target-project/.devcontainer/devcontainer.json"
	definition := labtest.Decode[map[string]any](t, l.Read(projectDefinition))

	definition["runArgs"] = append(definition["runArgs"].([]any), "--tmpfs=/tmp:rw,mode=1777,size=64m")
	l.JSON(projectDefinition, definition)
	l.Run("image-build", "podman", "build", "--jobs=1", "--memory=512m", "--build-arg", "FIXTURE_OWNER="+l.Owner, "--tag", image, "tests/agent-features/fixture/target-project/.devcontainer")
	t.Cleanup(func() { l.ProfileCleanup(project, image) })
	projectBefore := l.Snapshot(filepath.Join(project, ".devcontainer"))
	l.JSON("project.before.json", projectBefore)
	t.Cleanup(func() { l.Equal(l.Snapshot(filepath.Join(project, ".devcontainer")), projectBefore) })
	l.Write("sentinel.txt", []byte("unrelated synthetic bytes\n"), 0640)
	sentinelBefore := l.Snapshot(l.Path("sentinel.txt"))
	t.Cleanup(func() { l.Equal(l.Snapshot(l.Path("sentinel.txt")), sentinelBefore) })
	binary := l.Binary(os.Getenv("NATIVE_CHECK_BINARY"))
	subject := l.Up(binary, "fresh-local", project, profile)
	l.Equal(subject.Reused, false)
	l.Write("target.id", []byte(subject.ContainerID+"\n"), 0600)
	l.Target("fresh-local", subject.ContainerID, project)

	log := string(l.Read("fresh-local.log"))
	tools, dotfiles := strings.Index(log, "Agent tools installed:"), strings.Index(log, "Agent dotfiles installed:")

	if tools < 0 || dotfiles <= tools {
		t.Fatal("local Feature installation events missing or reversed; inspect fresh-local.log")
	}

	for _, line := range strings.Split(log, "\n") {
		if strings.Contains(line, "Agent tools installed:") || strings.Contains(line, "Agent dotfiles installed:") {
			t.Log(line)
		}
	}

	inspected := labtest.Decode[[]struct {
		Mounts []struct {
			Type                string
			Source, Destination string
			RW                  bool
		}
	}](t, l.Read("fresh-local-inspect.json"))

	for _, mount := range inspected[0].Mounts {
		if strings.Contains(mount.Destination, "podman.sock") || mount.Destination == "/run/dev-coordination.lock" ||
			mount.Source == l.Repo || strings.HasPrefix(mount.Source, config+"/") || mount.Source == config ||
			strings.HasPrefix(mount.Source, seed+"/") || mount.Source == seed ||
			(mount.Type == "bind" && mount.Source != project) {
			t.Fatalf("target has an unexpected authority/source mount: %+v", mount)
		}
	}

	exec := func(name string, args ...string) string {
		return strings.TrimSpace(l.Run("target-"+name, "podman", append([]string{"exec", "--workdir", project, subject.ContainerID}, args...)...))
	}

	l.Equal(exec("identity", "id", "-un"), "nonroot")
	l.Equal(exec("uid", "id", "-u"), "1000")
	l.Equal(exec("zsh", "zsh", "-f", "-c", "print -r -- synthetic-zsh"), "synthetic-zsh")
	version := exec("opencode-version", "opencode", "--version")

	if !regexp.MustCompile(`^1\.[0-9]+\.[0-9]+$`).MatchString(version) {
		t.Fatalf("expected stable major-1 OpenCode, got %q", version)
	}

	exec("opencode-help", "opencode", "--help")
	functional := exec("functional", "bash", filepath.Join(project, "functional.sh"))

	l.Contains(functional, "before")
	l.Contains(functional, "after")
	l.Contains(functional, "synthetic-functionality-passed")

	for _, relative := range []string{".vimrc", ".config/devcorator/agent.conf"} {
		l.Equal(l.Run("target-payload-"+filepath.Base(relative), "podman", "exec", subject.ContainerID, "cat", "/home/nonroot/"+relative), string(mustRead(t, filepath.Join(seed, "features/dotfiles/home", relative))))
		l.Equal(exec("mode-"+filepath.Base(relative), "stat", "-c", "%u:%g %a", "/home/nonroot/"+relative), "1000:1000 644")
	}

	l.Run("lab-unoverlaid-after", "bash", "-euc", `test ! -e /home/nonroot/.vimrc; test ! -e /home/nonroot/.config/devcorator/agent.conf; ! command -v opencode`)
}

func mustRead(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)

	labtest.Must(t, err)
	return data
}
