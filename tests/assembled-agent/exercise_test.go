package assembledagent_test

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jonathan-tyler/devcorator/tests/internal/labtest"
)

func TestMain(m *testing.M) { labtest.Main(m) }

type agentScenario struct {
	l                        *labtest.Lab
	binary, project, profile string
	tools, dotfiles          string
	manifests                map[string]labtest.Manifest
	subject                  labtest.NativeResult
	images                   map[string][]string
}

func TestPublishedAgent(t *testing.T) {
	l := labtest.Open(t, os.Getenv("FEATURE_OUTPUT"), os.Getenv("FEATURE_OWNER"))

	t.Cleanup(func() { l.RemoveTrees("target-project", "overlay-profiles", "tmp", "packages") })
	l.ProtectRepository()
	l.CheckCLIVersion()

	s := &agentScenario{
		l: l, project: l.Path("target-project"), profile: l.Path("overlay-profiles/agent"),
		tools:     os.Getenv("FEATURE_REGISTRY") + "/agent/tools-agent:1",
		dotfiles:  os.Getenv("FEATURE_REGISTRY") + "/agent/dotfiles-agent:1",
		manifests: map[string]labtest.Manifest{}, images: map[string][]string{},
	}

	image := "localhost/" + l.Owner + "-project:latest"
	secret := l.Owner + "-auth"
	l.Setenv("OVERLAY_PROFILE_IMAGE", image)
	l.Setenv("OVERLAY_PROFILE_SUBJECT_NAME", l.Owner+"-subject")
	l.Setenv("TMPDIR", l.Path("tmp"))
	l.Setenv("REGISTRY_AUTH_FILE", l.Path("registry-auth.json"))
	l.Setenv("XDG_CONFIG_HOME", l.Path("settings"))
	l.Write("registry-auth.json", []byte("{}\n"), 0600)
	labtest.Must(t, os.MkdirAll(l.Path("tmp"), 0700))
	s.binary = l.Binary(os.Getenv("NATIVE_CHECK_BINARY"))
	l.Run("image-build", "podman", "build", "--jobs=1", "--memory=512m", "--tag", image, "tests/agent-features/fixture/target-project/.devcontainer")
	l.Run("project-image", "podman", "image", "inspect", image)

	t.Cleanup(func() { l.ProfileCleanup(s.project, image) })

	sentinel := strings.TrimSpace(l.Run("sentinel-create", "podman", "create", "--name", l.Owner+"-agent-sentinel", "--label", "devcorator.test-consumer="+l.Owner, labtest.Base))

	t.Logf("agent preservation sentinel=%s", sentinel)

	beforeSentinel := l.Run("sentinel-before", "podman", "inspect", sentinel)

	t.Cleanup(func() {
		l.Equal(l.Cleanup("podman", "inspect", sentinel), strings.TrimSpace(beforeSentinel))
		l.Cleanup("podman", "image", "exists", labtest.Base)
		l.Cleanup("podman", "rm", sentinel)
	})

	l.Copy(filepath.Join(l.Repo, "tests/profile-runtime/fixture/target-project"), s.project)
	l.Copy(filepath.Join(l.Repo, "tests/assembled-agent/event.sh"), filepath.Join(s.project, ".devcontainer/event.sh"))

	configName := "target-project/.devcontainer/devcontainer.json"
	config := labtest.Decode[map[string]any](t, l.Read(configName))

	config["image"] = image
	config["runArgs"] = append(config["runArgs"].([]any), "--tmpfs=/tmp:rw,mode=1777,size=64m")
	l.JSON(configName, config)

	for _, feature := range []string{"tools", "dotfiles"} {
		l.Copy(filepath.Join(l.Repo, "examples/profiles/agent/features", feature), filepath.Join(s.profile, feature+"-agent"))
	}

	l.Write("overlay-profiles/agent/dotfiles-agent/home/.config/devcorator/agent.conf", []byte("environment=synthetic\neditor=vi\nrevision=first\n"), 0644)

	metadataName := "overlay-profiles/agent/dotfiles-agent/devcontainer-feature.json"
	metadata := labtest.Decode[map[string]any](t, l.Read(metadataName))

	metadata["installsAfter"] = []string{strings.TrimSuffix(s.tools, ":1")}
	l.JSON(metadataName, metadata)
	l.JSON("overlay-profiles/agent/devcontainer.json", map[string]any{"features": map[string]any{s.dotfiles: map[string]any{}, s.tools: map[string]any{}}})

	sources := []string{filepath.Join(s.project, ".devcontainer"), filepath.Join(s.profile, "devcontainer.json")}
	beforeSources := l.Snapshot(sources...)

	l.JSON("sources.before.json", beforeSources)

	t.Cleanup(func() { l.Equal(l.Snapshot(sources...), beforeSources) })

	cases := []struct {
		name string
		run  func(*testing.T)
	}{
		{"FreshPublicationAndReadiness", s.freshPublication},
		{"RestartAttachAndRequiredHookFailure", s.lifecycle},
		{"DotfilesAdvanceReusesToolsButNotRuntime", s.dotfilesUpdate},
		{"ToolsAdvanceInvalidatesDownstreamLayers", s.toolsUpdate},
		{"MissingAndInvalidConfiguredAuth", s.rejectedAuth},
		{"ReadOnlyConfiguredAuthAndArtifactExclusion", func(t *testing.T) { s.configuredAuth(t, secret) }},
	}

	for _, scenario := range cases {
		if !t.Run(scenario.name, scenario.run) {
			t.Fatal("stopping dependent scenarios after failed prerequisite")
		}
	}
}

func (s *agentScenario) publish(phase, feature string) {
	s.l.Publish(phase+"-"+feature, filepath.Join(s.profile, feature), "agent")
}

func (s *agentScenario) resolve(phase string) {
	for _, feature := range []string{"tools-agent", "dotfiles-agent"} {
		s.manifests[phase+"-"+feature] = s.l.Resolve(phase+"-"+feature, "agent/"+feature)
	}
}

func (s *agentScenario) fresh(phase, version, revision string) {
	l := s.l

	s.subject = l.Up(s.binary, phase, s.project, s.profile)
	l.Equal(s.subject.Reused, false)

	log := string(l.Read(phase + ".log"))

	l.Equal(strings.Count(log, "Resolving Feature dependencies for"), 2)
	l.Equal(strings.Contains(log, "COMMIT dev_container_feature_content_temp"), false)

	lockPath := filepath.Join(s.subject.EffectiveWorkspace, ".devcontainer/devcontainer-lock.json")
	lock, err := os.ReadFile(lockPath)

	labtest.Must(l.T, err)
	l.Write(phase+"-lock.json", lock, 0600)

	entries := labtest.Decode[struct {
		Features map[string]struct{ Resolved string }
	}](l.T, lock)

	for _, feature := range []string{"tools-agent", "dotfiles-agent"} {
		ref := os.Getenv("FEATURE_REGISTRY") + "/agent/" + feature + ":1"
		l.Equal(entries.Features[ref].Resolved, s.manifests[phase+"-"+feature].CanonicalID)
	}

	container := l.Target(phase, s.subject.ContainerID, s.project)
	image := labtest.Decode[[]struct{ RootFS struct{ Layers []string } }](l.T, []byte(l.Run(phase+"-image", "podman", "image", "inspect", container.Image)))

	l.Equal(len(image), 1)
	s.images[phase] = image[0].RootFS.Layers
	l.Run(phase+"-history", "podman", "history", "--no-trunc", container.Image)
	s.runtime(phase, version, revision)
}

// Runtime observations enter the exact target returned by native up, never the lab.
func (s *agentScenario) runtime(phase, version, revision string) {
	l := s.l
	id := s.subject.ContainerID
	exec := func(name string, args ...string) string {
		return strings.TrimSpace(l.Run(phase+"-runtime-"+name, "podman", append([]string{"exec", "--workdir", s.project, id}, args...)...))
	}

	l.Equal(exec("identity", "id", "-un"), "nonroot")
	l.Equal(exec("uid", "id", "-u"), "1000")
	l.Equal(exec("home", "printenv", "HOME"), "/home/nonroot")
	l.Equal(exec("tmp-mode", "stat", "-c", "%a", "/tmp"), "1777")
	l.Equal(exec("version", "opencode", "--version"), version)
	exec("help", "opencode", "--help")
	l.Contains(exec("vim-package", "bash", "-c", `rpm -qf "$(command -v vi)"`), "vim")
	exec("edit-input", "bash", "-c", "printf 'before\\n' > /tmp/functional-edit")
	exec("edit", "vi", "-u", "NONE", "-i", "NONE", "-n", "-es", "/tmp/functional-edit", "-c", "%s/before/after/", "-c", "wq")
	l.Equal(exec("edit-result", "cat", "/tmp/functional-edit"), "after")
	exec("edit-cleanup", "rm", "/tmp/functional-edit")
	l.Equal(exec("vimrc", "cat", "/home/nonroot/.vimrc"), "set nocompatible\nset backspace=indent,eol,start")
	l.Equal(exec("dotfiles", "cat", "/home/nonroot/.config/devcorator/agent.conf"), "environment=synthetic\neditor=vi\nrevision="+revision)

	for i, name := range []string{".vimrc", ".config/devcorator/agent.conf"} {
		l.Equal(exec(fmt.Sprintf("mode-%d", i), "stat", "-c", "%u:%g %a", "/home/nonroot/"+name), "1000:1000 644")
	}
}

func (s *agentScenario) freshPublication(t *testing.T) {
	s.l = s.l.With(t)
	l := s.l
	s.publish("fresh", "tools-agent")
	s.publish("fresh", "dotfiles-agent")
	s.resolve("fresh")
	l.Equal(l.ArchiveFile("fresh-tools-agent.tgz", "release.env"), l.Read("overlay-profiles/agent/tools-agent/release.env"))
	l.Equal(l.ArchiveFile("fresh-dotfiles-agent.tgz", "home/.config/devcorator/agent.conf"), l.Read("overlay-profiles/agent/dotfiles-agent/home/.config/devcorator/agent.conf"))
	s.fresh("fresh", "1.19.5", "first")

	log := string(l.Read("fresh.log"))
	tools, dotfiles := strings.Index(log, "Agent tools installed:"), strings.Index(log, "Agent dotfiles installed:")

	if tools < 0 || dotfiles <= tools {
		t.Fatal("published Feature installation order missing or reversed")
	}

	providers := l.Run("auth-omitted-process", "podman", "exec", s.subject.ContainerID, "opencode", "--pure", "providers", "list")

	l.Contains(providers+string(l.Read("auth-omitted-process.log")), "0 credentials")
	s.events("fresh")
}

func (s *agentScenario) events(phase string) {
	data, err := os.ReadFile(filepath.Join(s.project, "events.log"))

	labtest.Must(s.l.T, err)
	s.l.Write(phase+".events", data, 0600)
}

func (s *agentScenario) lifecycle(t *testing.T) {
	s.l = s.l.With(t)
	l := s.l
	id := s.subject.ContainerID
	l.Run("stop-for-restart", "podman", "stop", id)
	s.subject = l.Up(s.binary, "restart", s.project, s.profile)
	l.Equal(s.subject.ContainerID, id)
	l.Equal(s.subject.Reused, true)

	lock, err := os.ReadFile(filepath.Join(s.subject.EffectiveWorkspace, ".devcontainer/devcontainer-lock.json"))

	labtest.Must(t, err)
	l.Equal(lock, l.Read("fresh-lock.json"))
	s.events("restart")
	l.Run("attach", "devcontainer", "run-user-commands", "--workspace-folder", s.subject.EffectiveWorkspace, "--config", s.subject.EffectiveConfig, "--container-id", id, "--docker-path", "podman", "--docker-compose-path", "/usr/bin/false")
	s.events("attach")
	assertNativeLifecycle(t, l.Dir)
	l.Write("target-project/fail-required-hook", nil, 0600)
	t.Cleanup(func() { labtest.Must(t, os.Remove(filepath.Join(s.project, "fail-required-hook"))) })
	l.Run("stop-for-failure", "podman", "stop", id)

	out, diagnostics, err := l.Command(labtest.Context(), "failure", s.binary, "up", "--workspace-folder", s.project,
		"--config", filepath.Join(s.project, ".devcontainer/devcontainer.json"), "--overlay", s.profile)
	var exit *exec.ExitError

	if !errors.As(err, &exit) || exit.ExitCode() != 1 {
		t.Fatalf("expected native up exit 1 after the required target hook, got %v", err)
	}

	l.Contains(diagnostics, "Synthetic required hook failure")
	failure := labtest.Decode[struct{ Outcome, Message, Description, ContainerID string }](t, []byte(out))

	l.Equal(failure.Outcome, "error")
	l.Equal(failure.ContainerID, id)
	l.Contains(failure.Message, "event.sh post-start")
	l.Contains(failure.Description, "postStartCommand")
	l.Target("failed-required-hook", id, s.project)
}

func (s *agentScenario) version(feature, version string) {
	name := "overlay-profiles/agent/" + feature + "/devcontainer-feature.json"
	metadata := labtest.Decode[map[string]any](s.l.T, s.l.Read(name))

	metadata["version"] = version
	s.l.JSON(name, metadata)
}

func (s *agentScenario) dotfilesUpdate(t *testing.T) {
	s.l = s.l.With(t)
	l := s.l
	s.version("dotfiles-agent", "1.1.0")
	l.Write("overlay-profiles/agent/dotfiles-agent/home/.config/devcorator/agent.conf", []byte("environment=synthetic\neditor=vi\nrevision=second\n"), 0644)
	s.publish("dotfiles", "dotfiles-agent")
	s.resolve("dotfiles")
	l.Equal(s.manifests["fresh-tools-agent"], s.manifests["dotfiles-tools-agent"])

	if s.manifests["fresh-dotfiles-agent"].CanonicalID == s.manifests["dotfiles-dotfiles-agent"].CanonicalID {
		t.Fatal("dotfiles channel did not advance")
	}

	id := s.subject.ContainerID
	l.Run("stop-after-publish", "podman", "stop", id)
	s.subject = l.Up(s.binary, "reuse-after-publish", s.project, s.profile)
	l.Equal(s.subject.ContainerID, id)
	l.Equal(s.subject.Reused, true)
	s.runtime("unchanged", "1.19.5", "first")
	l.Run("remove-before-dotfiles", "podman", "rm", "-f", id)
	s.fresh("dotfiles", "1.19.5", "second")
	l.Equal(strings.Contains(string(l.Read("dotfiles.log")), "Agent tools installed:"), false)
	l.Contains(string(l.Read("dotfiles.log")), "Agent dotfiles installed:")

	old, updated := s.images["fresh"], s.images["dotfiles"]

	l.Equal(len(updated), len(old))

	if len(old) < 2 {
		t.Fatal("missing independent engine layer observations")
	}

	l.Equal(updated[:len(updated)-2], old[:len(old)-2])
	assertChangedLayers(t, old, updated, 2)
}

func (s *agentScenario) toolsUpdate(t *testing.T) {
	s.l = s.l.With(t)
	l := s.l
	l.Run("remove-before-tools", "podman", "rm", "-f", s.subject.ContainerID)
	s.version("tools-agent", "1.1.0")
	l.Copy(filepath.Join(l.Repo, "tests/assembled-agent/changed-release.env"), filepath.Join(s.profile, "tools-agent/release.env"))
	s.publish("tools", "tools-agent")
	s.resolve("tools")
	l.Equal(s.manifests["tools-dotfiles-agent"], s.manifests["dotfiles-dotfiles-agent"])

	if s.manifests["tools-tools-agent"].CanonicalID == s.manifests["dotfiles-tools-agent"].CanonicalID {
		t.Fatal("tools channel did not advance")
	}

	s.fresh("tools", "1.19.4", "second")
	l.Contains(string(l.Read("tools.log")), "Agent tools installed:")
	l.Contains(string(l.Read("tools.log")), "Agent dotfiles installed:")
	assertChangedLayers(t, s.images["dotfiles"], s.images["tools"], 4)
}

func assertChangedLayers(t *testing.T, old, updated []string, count int) {
	t.Helper()

	if len(old) != len(updated) || len(old) < count {
		t.Fatalf("insufficient layer observations: old=%d new=%d required=%d", len(old), len(updated), count)
	}

	for offset := 1; offset <= count; offset++ {
		if old[len(old)-offset] == updated[len(updated)-offset] {
			t.Errorf("expected changed layer at tail offset %d", offset)
		}
	}
}

func (s *agentScenario) rejectedAuth(t *testing.T) {
	s.l = s.l.With(t)
	l := s.l
	l.Run("remove-before-auth", "podman", "rm", "-f", s.subject.ContainerID)
	l.JSON("settings/devcorator/config.jsonc", map[string]string{"authSecret": l.Owner + "-auth-missing"})
	l.Reject("missing", "cannot access named Podman auth secret", s.binary, "up", "--workspace-folder", s.project, "--overlay", s.profile)
	l.Write("settings/devcorator/config.jsonc", []byte(`{"authSecret":42}`), 0600)
	l.Reject("invalid", "authSecret", s.binary, "up", "--workspace-folder", s.project, "--overlay", s.profile)
	l.JSON("settings/devcorator/config.jsonc", map[string]string{"authSecret": "/synthetic/auth.json"})
	l.Reject("invalid-name", "authSecret", s.binary, "up", "--workspace-folder", s.project, "--overlay", s.profile)
}

func (s *agentScenario) configuredAuth(t *testing.T, secret string) {
	s.l = s.l.With(t)
	l := s.l
	key := make([]byte, 32)
	_, err := rand.Read(key)

	labtest.Must(t, err)
	l.JSON("dummy-auth.json", map[string]any{"synthetic": map[string]string{"type": "api", "key": hex.EncodeToString(key)}})
	l.Run("secret-create", "podman", "secret", "create", secret, l.Path("dummy-auth.json"))

	t.Cleanup(func() {
		l.Cleanup("podman", "secret", "rm", secret)
		labtest.Must(t, os.Remove(l.Path("dummy-auth.json")))
	})

	l.JSON("settings/devcorator/config.jsonc", map[string]string{"authSecret": secret})

	before := l.Read("settings/devcorator/config.jsonc")

	s.subject = l.Up(s.binary, "auth", s.project, s.profile)
	l.Equal(l.Read("settings/devcorator/config.jsonc"), before)

	container := l.Target("auth", s.subject.ContainerID, s.project)

	l.Equal(container.Config.Labels["devcorator.auth-secret"], secret)

	authPath := "/home/nonroot/.local/share/opencode/auth.json"
	assertAuth := func(phase string) {
		// Never persist or print returned secret bytes, including on mismatch.
		command := []string{"exec", s.subject.ContainerID, "sha256sum", authPath}
		out := l.Run(phase, "podman", command...)
		want := strings.TrimPrefix(labtest.Digest(l.Read("dummy-auth.json")), "sha256:") + "  " + authPath
		l.Equal(strings.TrimSpace(out), want)
	}

	assertAuth("auth-bytes-before")

	process := l.Run("auth-process", "podman", "exec", s.subject.ContainerID, "opencode", "--pure", "providers", "list")

	process += string(l.Read("auth-process.log"))
	l.Contains(process, "Synthetic")
	l.Contains(process, "1 credentials")
	l.Equal(strings.TrimSpace(l.Run("auth-mode", "podman", "exec", s.subject.ContainerID, "stat", "-c", "%a %u:%g", authPath)), "400 1000:1000")
	l.Reject("auth-write", "Permission denied", "podman", "exec", s.subject.ContainerID, "bash", "-c", "printf invalid > "+authPath)
	assertAuth("auth-bytes-after")
	l.Run("image-save", "podman", "save", "--format", "oci-archive", "--output", l.Path("image.oci.tar"), container.Image)
	l.Run("package", "devcontainer", "features", "package", s.profile, "--output-folder", l.Path("packages/final"))
	assertDummyAuthExcluded(t, l.Dir, true)
}
