package runtimemounts_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// This opt-in group leaves successful subjects available for independent host observation.
// The caller owns the heavy-run lock and final exact-ID shutdown, including on interruption.
func TestRuntimeMounts(t *testing.T) {
	if os.Getenv("MOUNT_SYSTEM_LIVE") != "1" {
		t.Skip("requires the canonical development environment and independent host observation")
	}

	s := newSystem(t)
	s.must("build-product", "go", "build", "-trimpath", "-o", s.binary, "./cmd/devcorator")
	s.fixture()
	s.positive()
}

type system struct {
	t                  *testing.T
	repo, root, prefix string
	binary, caller     string
	workspace, config  string
	profile            string
	env                []string
	sequence           int
	subjects           map[string]string
	project            map[string]any
	mounts             []any
}

type observation struct {
	Start, Finish, Revision, Directory string
	Argv                               []string
	Exit                               int
	Stdout, Stderr                     string
}

func newSystem(t *testing.T) *system {
	t.Helper()
	repo, err := filepath.Abs("../..")

	if err != nil {
		t.Fatal(err)
	}

	root := os.Getenv("MOUNT_SYSTEM_ROOT")
	prefix := os.Getenv("MOUNT_SYSTEM_PREFIX")
	revision := os.Getenv("MOUNT_SYSTEM_REVISION")

	if !filepath.IsAbs(root) || !strings.HasPrefix(root, repo+"/tests/output/") ||
		!strings.HasPrefix(prefix, "devcorator-") || strings.ContainsAny(prefix, "/ \n") || len(revision) != 40 {
		t.Fatal("require an absolute fresh tests/output root, unique devcorator- prefix and exact revision")
	}

	if _, err := os.Stat("/run/.containerenv"); err != nil || os.Getuid() == 0 {
		t.Fatal("run only as nonroot in the canonical development environment")
	}

	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatalf("refuse an existing output root: %v", err)
	}

	s := &system{t: t, repo: repo, root: root, prefix: prefix, binary: root + "/devcorator",
		caller: root + "/caller", workspace: root + "/workspace", config: root + "/definition/devcontainer.json",
		profile: root + "/profile", subjects: map[string]string{}}

	for _, directory := range []string{s.caller, s.workspace, s.profile, root + "/definition", root + "/home", root + "/config/devcorator", root + "/docker", root + "/tmp"} {
		if err := os.MkdirAll(directory, 0700); err != nil {
			t.Fatal(err)
		}
	}

	// Pass only explicit synthetic roots to public processes; no default settings or auth input.
	s.env = []string{"PATH=/usr/local/bin:/usr/local/go/bin:/usr/bin:/usr/sbin:/bin:/sbin",
		"HOME=" + root + "/home", "XDG_CONFIG_HOME=" + root + "/config", "DOCKER_CONFIG=" + root + "/docker",
		"REGISTRY_AUTH_FILE=" + root + "/auth.json", "TMPDIR=" + root + "/tmp",
		"CONTAINER_HOST=unix:///run/podman/podman.sock", "GOTOOLCHAIN=local", "GOTELEMETRY=off",
		"GOPATH=/home/nonroot/go", "GOCACHE=/home/nonroot/.cache/go-build", "GOMAXPROCS=2", "GOFLAGS=-p=2",
		"SYNTH_SOURCE=" + root + "/environment", "DEV_PODMAN_EVENTS_SINCE=" + time.Now().UTC().Format(time.RFC3339Nano)}

	s.write(root+"/docker/config.json", map[string]any{"auths": map[string]any{}})
	s.write(root+"/auth.json", map[string]any{"auths": map[string]any{}})
	s.write(root+"/config/devcorator/config.jsonc", map[string]any{"dockerPath": "podman", "dockerComposePath": "/usr/bin/false", "profilesDirectory": root + "/unused-profiles"})
	got := strings.TrimSpace(string(s.must("revision", "git", "-C", repo, "rev-parse", "HEAD")))

	if got != revision {
		t.Fatalf("revision mismatch: %s != %s", got, revision)
	}

	if len(s.must("clean-worktree", "git", "-C", repo, "status", "--porcelain=v1", "--untracked-files=all")) != 0 {
		t.Fatal("commit the campaign before live execution")
	}

	if strings.TrimSpace(string(s.must("rootless", "podman", "info", "--format", "{{.Host.Security.Rootless}}"))) != "true" {
		t.Fatal("requires rootless engine")
	}

	if len(bytes.TrimSpace(s.must("initial-subjects", "podman", "ps", "-aq", "--filter", "label=devcorator.mount-system="+prefix))) != 0 {
		t.Fatal("refuse to adopt existing subjects")
	}

	return s
}

func (s *system) run(label, executable string, args ...string) ([]byte, []byte, error) {
	s.t.Helper()
	s.sequence++
	stem := fmt.Sprintf("%03d-%s", s.sequence, label)
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	command := exec.CommandContext(ctx, executable, args...)
	command.Env = s.env
	command.Dir = s.caller

	if executable == "go" {
		command.Dir = s.repo
	}

	var stdout, stderr bytes.Buffer
	command.Stdout, command.Stderr = &stdout, &stderr
	start := time.Now().UTC()
	err := command.Run()
	finish := time.Now().UTC()
	exit := 0

	if err != nil {
		exit = -1

		if command.ProcessState != nil {
			exit = command.ProcessState.ExitCode()
		}
	}

	s.text(s.root+"/"+stem+".stdout", stdout.String())
	s.text(s.root+"/"+stem+".stderr", stderr.String())
	s.write(s.root+"/"+stem+".json", observation{start.Format(time.RFC3339Nano), finish.Format(time.RFC3339Nano),
		os.Getenv("MOUNT_SYSTEM_REVISION"), command.Dir, append([]string{executable}, args...), exit, stem + ".stdout", stem + ".stderr"})
	s.t.Logf("%s: exit=%d elapsed=%s", stem, exit, finish.Sub(start))
	return stdout.Bytes(), stderr.Bytes(), err
}

func (s *system) must(label, executable string, args ...string) []byte {
	s.t.Helper()
	out, diagnostic, err := s.run(label, executable, args...)

	if err != nil {
		s.t.Fatalf("%s: %v\n%s\n%s", label, err, out, diagnostic)
	}

	return out
}

func (s *system) text(path, value string) {
	s.t.Helper()

	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		s.t.Fatal(err)
	}

	if err := os.WriteFile(path, []byte(value), 0600); err != nil {
		s.t.Fatal(err)
	}
}

func (s *system) write(path string, value any) {
	s.t.Helper()
	data, err := json.MarshalIndent(value, "", "  ")

	if err != nil {
		s.t.Fatal(err)
	}

	s.text(path, string(data)+"\n")
}

func (s *system) fixture() {
	for _, source := range []string{"readonly", "writable", "environment", "workspace/data", "project", "nested"} {
		s.text(s.root+"/"+source+"/payload", "synthetic-"+source+"-"+s.prefix+"\n")
	}

	s.text(s.root+"/definition/context/Containerfile", "FROM registry.access.redhat.com/hi/go@sha256:e02dc19c8bb988b8a3b04503aa1ae6bdd11e94ac94352fbc3622d3e5d9a82ee6\nUSER 0\nRUN groupadd --gid 1001 nonroot && useradd --uid 1000 --gid 1001 --create-home nonroot\nUSER nonroot\nCMD [\"sleep\",\"infinity\"]\n")
	s.project = map[string]any{
		"build":         map[string]any{"context": "./context", "dockerfile": "Containerfile", "options": []string{"--memory=4g", "--jobs=1"}},
		"containerUser": "nonroot", "remoteUser": "nonroot", "updateRemoteUserUID": false,
		"workspaceFolder": "/workspace", "workspaceMount": "source=${localWorkspaceFolder},target=/workspace,type=bind",
		"containerEnv": map[string]any{"PROJECT_FACILITY": "preserved"}, "postStartCommand": "test \"$PROJECT_FACILITY\" = preserved && touch /tmp/project-hook",
		"runArgs":  []string{"--userns=keep-id", "--security-opt=no-new-privileges", "--security-opt=label=disable", "--cpus=2", "--memory=4g", "--pids-limit=512", "--label=devcorator.mount-system=" + s.prefix},
		"mounts":   []any{"source=" + s.root + "/project,target=/protected/inner,type=bind,readonly"},
		"features": map[string]any{},
	}

	s.mounts = []any{
		"source=" + s.root + "/readonly,target=/proof-ro,type=bind,readonly,bind-propagation=rprivate",
		map[string]any{"type": "bind", "source": s.root + "/writable", "target": "/proof-rw"},
		"source=${localEnv:SYNTH_SOURCE},target=/proof-env,type=bind,readonly",
		"source=${localWorkspaceFolder}/data,target=/proof-workspace,type=bind,readonly",
		map[string]any{"type": "volume", "source": s.prefix + "-volume", "target": "/proof-volume"},
		"source=" + s.root + "/nested,target=/protected/inner/child,type=bind,readonly",
	}

	s.write(s.config, s.project)
	s.write(s.profile+"/devcontainer.json", map[string]any{"name": "synthetic mounts", "features": map[string]any{}, "mounts": s.mounts})
}

func (s *system) arguments(operation, identity string, profiled bool) []string {
	args := []string{operation, "--workspace-folder", s.workspace, "--config", s.config,
		"--docker-path", "podman", "--docker-compose-path", "/usr/bin/false", "--log-level", "debug"}

	if operation == "up" {
		args = append(args, "--id-label", "devcontainer.local_folder="+s.workspace, "--id-label", "devcontainer.config_file="+s.config,
			"--id-label", "devcorator.mount-case="+s.prefix+"-"+identity, "--no-lockfile")
	} else if operation == "build" {
		args = append(args, "--no-lockfile")
	}

	if profiled {
		args = append(args, "--profile", s.profile)
	}

	return args
}

func (s *system) up(identity string, profiled bool) string {
	executable := "devcontainer"

	if profiled {
		executable = s.binary
	}

	data := s.must(identity+"-up", executable, s.arguments("up", identity, profiled)...)
	var result struct {
		ContainerID string `json:"containerId"`
	}

	if err := json.Unmarshal(bytes.TrimSpace(data), &result); err != nil || len(result.ContainerID) != 64 {
		s.t.Fatalf("up must return an exact ID: %s", data)
	}

	s.subjects[identity] = result.ContainerID
	s.write(s.root+"/subjects.json", s.subjects)
	s.must(identity+"-inspect", "podman", "inspect", result.ContainerID)
	return result.ContainerID
}

func (s *system) positive() {
	id := s.up("profiled", true)
	s.must("installed-project", "podman", "exec", "--user", "nonroot", id, "sh", "-c", "test -f /tmp/project-hook && test \"$PROJECT_FACILITY\" = preserved && test \"$(id -u)\" = 1000")
	out := s.must("read-only-bytes", "podman", "exec", "--user", "nonroot", id, "cat", "/proof-ro/payload")

	if string(out) != "synthetic-readonly-"+s.prefix+"\n" {
		s.t.Fatal("binding did not expose expected synthetic bytes")
	}

	_, diagnostic, err := s.run("read-only-denial", "podman", "exec", "--user", "nonroot", id, "sh", "-c", "printf changed > /proof-ro/payload")

	if err == nil || !strings.Contains(string(diagnostic), "Read-only file system") {
		s.t.Fatalf("expected mount enforcement, not owner/mode denial: %v %s", err, diagnostic)
	}

	s.must("writable-update", "podman", "exec", "--user", "nonroot", id, "sh", "-c", "printf writable-update > /proof-rw/payload")
}
