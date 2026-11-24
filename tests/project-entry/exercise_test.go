package projectentry_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jonathan-tyler/devcorator/tests/internal/labtest"
)

func TestMain(m *testing.M) { labtest.Main(m) }

type route struct {
	l       *labtest.Lab
	binary  string
	config  string
	profile string
	args    []string
	ids     []string
}

func TestLocalProjectEntry(t *testing.T) {
	if os.Getenv("LOCAL_PROJECT_ENTRY_LIVE") != "1" {
		t.Skip("requires an exclusively owned local-entry fixture and host shutdown")
	}

	l := labtest.Open(t, os.Getenv("FEATURE_OUTPUT"), os.Getenv("FEATURE_OWNER"))

	l.ProtectRepository()
	l.Setenv("XDG_CONFIG_HOME", l.Path("settings"))
	l.Setenv("TMPDIR", l.Path("tmp"))
	labtest.Must(t, os.MkdirAll(l.Path("tmp"), 0700))
	l.Write("settings/devcorator/config.jsonc", []byte("{}\n"), 0600)

	r := &route{l: l, binary: l.Binary(os.Getenv("NATIVE_CHECK_BINARY")),
		config: filepath.Join(l.Repo, ".devcontainer/devcontainer.json"), profile: l.Path("profile")}

	r.args = []string{"--workspace-folder", l.Repo, "--config", r.config,
		"--docker-path", "podman", "--docker-compose-path", "/usr/bin/false"}
	l.Copy(filepath.Join(l.Repo, "tests/project-entry/features"), filepath.Join(r.profile, "features"))
	l.JSON("profile/features/tools/devcontainer-feature.json", map[string]any{"id": "tools"})
	l.JSON("profile/features/dotfiles/devcontainer-feature.json", map[string]any{
		"id": "dotfiles", "installsAfter": []string{"./features/tools"},
	})

	l.Write("profile/features/dotfiles/payload", []byte("first\n"), 0644)
	r.profileInputs("./features/tools", "./features/dotfiles")
	sources := l.Snapshot(r.config, r.profile, l.Path("settings"))

	t.Cleanup(func() { l.Equal(l.Snapshot(r.config, r.profile, l.Path("settings")), sources) })
	t.Cleanup(func() {
		for _, id := range r.ids {
			l.Cleanup("podman", "stop", id)
		}
	})

	native := r.up("unprepared-native", "devcontainer", false)
	l.Equal(r.up("unprepared-reuse", r.binary, true), native)
	r.rejectEntry("unprepared", native, "first", "profile facilities")
	fresh := r.up("customized", r.binary, false)

	r.enter("customized", fresh, "first")
	r.rejectEntry("wrong-payload", fresh, "missing", "profile facilities")
}

func TestPublishedProjectEntry(t *testing.T) {
	l := labtest.Open(t, os.Getenv("FEATURE_OUTPUT"), os.Getenv("FEATURE_OWNER"))

	l.ProtectRepository()
	l.Setenv("XDG_CONFIG_HOME", l.Path("settings"))
	l.Setenv("TMPDIR", l.Path("tmp"))
	labtest.Must(t, os.MkdirAll(l.Path("tmp"), 0700))
	l.Write("settings/devcorator/config.jsonc", []byte("{}\n"), 0600)

	r := &route{l: l, binary: l.Binary(os.Getenv("NATIVE_CHECK_BINARY")),
		config: filepath.Join(l.Repo, ".devcontainer/devcontainer.json"), profile: l.Path("profile")}

	hostname, err := os.Hostname()

	labtest.Must(t, err)
	l.JSON("bootstrap-environment.json", map[string]string{
		"hostname":  hostname,
		"revision":  strings.TrimSpace(l.Run("bootstrap-revision", "git", "rev-parse", "HEAD")),
		"workspace": l.Repo, "config": r.config,
	})
	l.Run("bootstrap-toolchain", "go", "version")
	l.Run("bootstrap-native-cli", "devcontainer", "--version")
	l.Run("bootstrap-engine", "podman", "version")

	t.Cleanup(func() {
		for _, id := range r.ids {
			l.Cleanup("podman", "stop", id)
		}
	})

	r.args = []string{"--workspace-folder", l.Repo, "--config", r.config,
		"--docker-path", "podman", "--docker-compose-path", "/usr/bin/false"}

	// These are deliberately synthetic facilities, not an agent installation or harness.
	r.feature("tools", "1.0.0", "", true)
	r.feature("dotfiles", "1.0.0", "first\n", false)
	l.Publish("tools", l.Path("features/tools"), "project")
	l.Publish("dotfiles", l.Path("features/dotfiles"), "project")
	tools := l.Resolve("tools", "project/tools")
	dotfiles := l.Resolve("dotfiles", "project/dotfiles")

	r.profileInputs(tools.CanonicalID, dotfiles.CanonicalID)

	sourceProfile := r.profile
	sources := l.Snapshot(r.config, r.profile, l.Path("settings"))

	t.Cleanup(func() { l.Equal(l.Snapshot(r.config, sourceProfile, l.Path("settings")), sources) })

	sentinel := strings.TrimSpace(l.Run("sentinel-create", "podman", "create", "--name", l.Owner+"-sentinel", labtest.Base))
	before := l.Run("sentinel-before", "podman", "inspect", sentinel)

	t.Cleanup(func() {
		l.Equal(l.Cleanup("podman", "inspect", sentinel), strings.TrimSpace(before))
		l.Cleanup("podman", "rm", sentinel)
	})

	native := r.up("unprepared-native", "devcontainer", false)
	l.Equal(r.up("unprepared-reuse", r.binary, true), native)
	l.Contains(string(l.Read("unprepared-reuse.log")), "installed customization may differ")
	r.rejectEntry("unprepared", native, "first", "profile facilities")

	fresh := r.up("customized", r.binary, false)
	r.enter("customized", fresh, "first")
	firstReceipt := r.probe("first-receipt", fresh, "cat", "/usr/local/share/project-tools-receipt")
	firstLayers := r.layers("first", fresh)

	r.feature("dotfiles", "1.1.0", "second\n", false)
	l.Publish("dotfiles-update", l.Path("features/dotfiles"), "project")
	updated := l.Resolve("dotfiles-update", "project/dotfiles")
	l.Equal(l.Resolve("tools-unchanged", "project/tools").CanonicalID, tools.CanonicalID)

	if updated.CanonicalID == dotfiles.CanonicalID {
		t.Fatal("dotfiles publication did not advance")
	}

	// A new explicit profile path leaves both earlier subjects and their input intact.
	r.profile = l.Path("updated-profile")
	r.profileInputs(tools.CanonicalID, updated.CanonicalID)

	second := r.up("updated", r.binary, false)

	l.Equal(second == fresh, false)
	r.enter("updated", second, "second")
	l.Equal(r.probe("second-receipt", second, "cat", "/usr/local/share/project-tools-receipt"), firstReceipt)
	secondLayers := r.layers("second", second)

	l.Equal(len(secondLayers), len(firstLayers))

	if len(firstLayers) < 4 {
		t.Fatal("missing installed Feature layer observations")
	}

	l.Equal(secondLayers[:len(secondLayers)-2], firstLayers[:len(firstLayers)-2])
	l.Equal(secondLayers[len(secondLayers)-1] == firstLayers[len(firstLayers)-1], false)
	l.Equal(strings.Contains(string(l.Read("updated.log")), "Project tools installed"), false)
	l.Contains(string(l.Read("updated.log")), "Project dotfiles installed")
	r.failureCases(second)
}

func (r *route) feature(name, version, payload string, tools bool) {
	l := r.l
	metadata := map[string]any{"id": name, "name": "Synthetic project " + name, "version": version}
	l.Copy(filepath.Join(l.Repo, "tests/project-entry/features", name), l.Path("features/"+name))

	if !tools {
		metadata["installsAfter"] = []string{os.Getenv("FEATURE_REGISTRY") + "/project/tools"}
		l.Write("features/"+name+"/payload", []byte(payload), 0644)
	}

	l.JSON("features/"+name+"/devcontainer-feature.json", metadata)
}

func (r *route) profileInputs(tools, dotfiles string) {
	data := map[string]any{"features": map[string]any{tools: map[string]any{}, dotfiles: map[string]any{}}}
	name, err := filepath.Rel(r.l.Dir, filepath.Join(r.profile, "devcontainer.json"))

	labtest.Must(r.l.T, err)
	r.l.JSON(name, data)
}

func (r *route) selection(subject string) []string {
	return []string{"--filter", "label=devcontainer.local_folder=" + r.l.Repo,
		"--filter", "label=devcontainer.config_file=" + r.config,
		"--filter", "label=devcorator.project-entry=" + r.l.Owner,
		"--filter", "label=project.entry.subject=" + subject}
}

func (r *route) preflight(phase, subject, expected string) error {
	ids := strings.Fields(r.l.Run(phase+"-preflight", "podman", append([]string{"ps", "-aq", "--no-trunc"}, r.selection(subject)...)...))

	if expected == "" && len(ids) == 0 || len(ids) == 1 && ids[0] == expected {
		return nil
	}

	return fmt.Errorf("ambiguous, missing or unexpected candidate identity: %v", ids)
}

func (r *route) up(phase, program string, reuse bool) string {
	subject := phase
	expected := ""

	if reuse {
		subject = "unprepared-native"
		expected = r.ids[0]
	}

	id, err := r.launch(phase, subject, program, expected)

	labtest.Must(r.l.T, err)
	return id
}

func (r *route) launch(phase, subject, program, expected string) (string, error) {
	l := r.l
	candidates := l.Run(phase+"-initial", "podman", append([]string{"ps", "-aq", "--no-trunc"}, r.selection(subject)...)...)

	if err := r.preflight(phase, subject, expected); err != nil {
		return "", err
	}

	definition, err := os.ReadFile(r.config)

	labtest.Must(l.T, err)

	config := labtest.Decode[map[string]any](l.T, definition)

	config["runArgs"] = append(config["runArgs"].([]any), "--name="+l.Owner+"-"+subject)
	l.JSON(phase+"-config.json", config)

	args := append([]string{"up"}, r.args...)
	args = append(args, "--override-config", l.Path(phase+"-config.json"),
		"--id-label", "devcontainer.local_folder="+l.Repo,
		"--id-label", "devcontainer.config_file="+r.config,
		"--id-label", "devcorator.project-entry="+l.Owner,
		"--id-label", "project.entry.subject="+subject)

	if program == r.binary {
		args = append(args, "--profile", r.profile)
	}

	l.T.Logf("development subject workspace=%s config=%s subject=%s initial=%q owner=%s", l.Repo, r.config, subject, candidates, l.Owner)
	out, _, upErr := l.Command(labtest.Context(), phase, program, args...)
	observed := strings.Fields(l.Cleanup("podman", append([]string{"ps", "-aq", "--no-trunc"}, r.selection(subject)...)...))

	// Preserve exact ownership even when native up fails after creating a subject.
	for _, id := range observed {
		if !strings.Contains(strings.Join(r.ids, " "), id) {
			r.ids = append(r.ids, id)
		}
	}

	l.JSON("development-subjects.json", r.ids)

	if upErr != nil {
		return "", upErr
	}

	result := labtest.Decode[struct{ Outcome, ContainerID string }](l.T, []byte(out))

	l.Equal(result.Outcome, "success")
	l.Equal(len(result.ContainerID), 64)
	l.Equal(observed, []string{result.ContainerID})

	if program == r.binary && expected == "" {
		container := l.Target(phase+"-canonical", result.ContainerID, l.Repo)
		effectivePath := container.Config.Labels["devcorator.effective-config"]

		if !strings.HasPrefix(effectivePath, l.Path("tmp")+string(filepath.Separator)) {
			l.T.Fatal("effective definition escaped owned output")
		}

		data, err := os.ReadFile(effectivePath)

		labtest.Must(l.T, err)
		l.Write(phase+"-effective.json", data, 0600)

		effective := labtest.Decode[struct {
			Build   struct{ Dockerfile, Context, Target string }
			RunArgs []string
		}](l.T, data)

		l.Equal(effective.Build.Dockerfile, filepath.Join(l.Repo, "Containerfile"))
		l.Equal(effective.Build.Context, l.Repo)
		l.Equal(effective.Build.Target, "development")
		l.Contains(strings.Join(effective.RunArgs, " "), "--name="+l.Owner+"-"+subject)
	}

	return result.ContainerID, nil
}

func (r *route) probe(phase, id string, command ...string) string {
	return strings.TrimSpace(r.l.Run(phase, "podman", append([]string{"exec", "--user", "nonroot", "--workdir", r.l.Repo, id}, command...)...))
}

// This is the bounded synthetic route's gate, not ordinary up policy or a profile validator.
func (r *route) ready(phase, id, revision string) error {
	l := r.l
	containers := labtest.Decode[[]struct {
		ID     string `json:"Id"`
		State  struct{ Running bool }
		Config struct {
			User   string
			Labels map[string]string
		}
		Mounts []struct {
			Source, Destination string
			RW                  bool
		}
	}](l.T, []byte(l.Run(phase+"-identity", "podman", "inspect", id)))

	if len(containers) != 1 || containers[0].ID != id || !containers[0].State.Running {
		return fmt.Errorf("missing exact running identity")
	}

	c := containers[0]
	ids := strings.Fields(l.Run(phase+"-candidates", "podman", append([]string{"ps", "-aq", "--no-trunc"}, r.selection(c.Config.Labels["project.entry.subject"])...)...))

	if len(ids) != 1 || ids[0] != id {
		return fmt.Errorf("ambiguous or missing candidate identity")
	}

	mounted, socket := false, false

	for _, mount := range c.Mounts {
		mounted = mounted || mount.Source == l.Repo && mount.Destination == l.Repo
		socket = socket || mount.Source == os.Getenv("DEV_PODMAN_SOCKET") && mount.Destination == "/run/podman/podman.sock" && !mount.RW
	}

	if c.Config.User != "nonroot" || !mounted || !socket {
		return fmt.Errorf("inconsistent canonical user/workspace/socket identity")
	}

	_, _, err := l.Command(context.Background(), phase+"-facilities", "podman", "exec", "--user", "nonroot", "--workdir", l.Repo, id,
		"bash", "tests/project-entry/probe-ready.sh", l.Repo,
		strings.TrimSpace(l.Run(phase+"-revision", "git", "rev-parse", "HEAD")), os.Getenv("DEV_UID"), os.Getenv("DEV_GID"), revision)

	if err != nil {
		return fmt.Errorf("required profile facilities or project environment unavailable: %w", err)
	}

	return nil
}

func (r *route) enter(phase, id, revision string) {
	l := r.l

	labtest.Must(l.T, r.ready(phase, id, revision))
	l.Write("access/instructions.txt", []byte("Read the synthetic skill and use the permitted tool.\n"), 0644)
	l.Write("access/skills/synthetic.md", []byte("Use project-tool to print synthetic-tool.\n"), 0644)

	args := append([]string{"exec"}, r.args...)

	args = append(args, "--container-id", id, "bash", "tests/project-entry/probe-access.sh", l.Repo, l.Path("access"))
	l.Run(phase+"-exact-entry", "devcontainer", args...)
	l.Equal(string(l.Read("access/result.txt")), "synthetic-access-only\n")
}

func (r *route) rejectEntry(phase, id, revision, message string) {
	err := r.ready(phase, id, revision)

	if err == nil || !strings.Contains(err.Error(), message) {
		r.l.T.Fatalf("entry gate got %v; want %s", err, message)
	}

	r.l.Write(phase+"-rejection.txt", []byte(err.Error()+"\n"), 0600)
}

func (r *route) layers(phase, id string) []string {
	c := r.l.Target(phase, id, r.l.Repo)
	images := labtest.Decode[[]struct{ RootFS struct{ Layers []string } }](r.l.T,
		[]byte(r.l.Run(phase+"-image", "podman", "image", "inspect", c.Image)))

	r.l.Equal(len(images), 1)
	return images[0].RootFS.Layers
}

func (r *route) failureCases(id string) {
	l := r.l
	c := l.Target("rejection-source", id, l.Repo)
	args := []string{"create", "--name", l.Owner + "-duplicate", "--label", "devcontainer.local_folder=" + l.Repo,
		"--label", "devcontainer.config_file=" + r.config, "--label", "devcorator.project-entry=" + l.Owner,
		"--label", "project.entry.subject=updated", c.Image}

	duplicate := strings.TrimSpace(l.Run("duplicate-create", "podman", args...))
	retained := true

	l.T.Cleanup(func() {
		if retained {
			l.Cleanup("podman", "rm", duplicate)
		}
	})

	before := l.Run("ambiguous-before", "podman", "inspect", id, duplicate)
	_, err := r.launch("ambiguous-launch", "updated", r.binary, id)

	if err == nil {
		l.T.Fatal("ambiguous candidates did not prevent launch")
	}

	l.Write("ambiguous-launch-rejection.txt", []byte(err.Error()+"\n"), 0600)
	_, commandErr := os.Stat(l.Path("ambiguous-launch.command.txt"))

	l.Equal(os.IsNotExist(commandErr), true)
	r.rejectEntry("ambiguous", id, "second", "ambiguous")
	l.Equal(l.Run("ambiguous-after", "podman", "inspect", id, duplicate), before)
	l.Run("duplicate-remove", "podman", "rm", duplicate)
	retained = false

	before = l.Run("missing-before", "podman", "inspect", id)
	_, err = r.launch("missing-launch", "missing", r.binary, id)

	if err == nil {
		l.T.Fatal("missing expected candidate did not prevent launch")
	}

	l.Write("missing-launch-rejection.txt", []byte(err.Error()+"\n"), 0600)
	_, commandErr = os.Stat(l.Path("missing-launch.command.txt"))

	l.Equal(os.IsNotExist(commandErr), true)
	l.Equal(l.Run("missing-after", "podman", "inspect", id), before)

	// A separately owned runtime decoy has labels but none of the canonical mounts.
	args[2] = l.Owner + "-inconsistent"
	args[len(args)-2] = "project.entry.subject=inconsistent"
	decoy := strings.TrimSpace(l.Run("inconsistent-create", "podman", args...))

	l.T.Cleanup(func() { l.Cleanup("podman", "rm", "-f", decoy) })
	l.Run("inconsistent-start", "podman", "start", decoy)
	r.rejectEntry("inconsistent", decoy, "second", "inconsistent")
	r.rejectEntry("wrong-payload", id, "missing", "profile facilities")
	l.Write("access/result.txt", []byte("preserved\n"), 0644)
	l.Reject("failed-access", "Instructions unavailable", "devcontainer", append(append([]string{"exec"}, r.args...),
		"--container-id", id, "bash", "tests/project-entry/probe-access.sh", l.Repo, l.Path("access"), "missing")...)
	l.Equal(string(l.Read("access/result.txt")), "preserved\n")
}
