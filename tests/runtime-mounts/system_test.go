package runtimemounts_test

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"sort"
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
	s.nativeEquivalence()
	s.rejections()
	s.reuse()
	s.runtimeOnly()
	s.must("final-revision", "git", "-C", s.repo, "rev-parse", "HEAD")
	s.write(s.root+"/passed.json", map[string]any{"revision": os.Getenv("MOUNT_SYSTEM_REVISION"), "subjects": s.subjects})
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
		caller: root + "/caller", workspace: root + "/workspace", config: root + "/definition/.devcontainer/devcontainer.json",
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
	s.write(root+"/config/devcorator/config.jsonc", map[string]any{"dockerPath": "podman", "dockerComposePath": "/usr/bin/false", "overlayProfilesDirectory": root + "/unused-profiles"})
	got := strings.TrimSpace(string(s.must("revision", "git", "-C", repo, "rev-parse", "HEAD")))

	if got != revision {
		t.Fatalf("revision mismatch: %s != %s", got, revision)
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

	if err := os.MkdirAll(s.root+"/project/child", 0700); err != nil {
		s.t.Fatal(err)
	}

	for _, feature := range []struct{ directory, name string }{
		{s.workspace + "/.devcontainer/features/project-facility", "project"},
		{s.workspace + "/.devcontainer/features/additional-facility", "additional"},
		{s.workspace + "/.devcontainer/features/native-profile-facility", "profile"},
		{s.profile + "/profile-facility", "profile"},
	} {
		s.write(feature.directory+"/devcontainer-feature.json", map[string]any{"id": feature.name, "version": "1.0.0", "name": feature.name})
		s.text(feature.directory+"/install.sh", "#!/bin/sh\nset -eu\nmkdir -p /usr/local/share/mount-facilities\nprintf installed > /usr/local/share/mount-facilities/"+feature.name+"\n")
	}

	s.text(s.root+"/definition/.devcontainer/devcontainer-lock.json", "{\"features\":{}}\n")
	s.text(s.root+"/service.sock", "synthetic regular file, never an engine or auth socket\n")
	s.text(s.root+"/definition/context/Containerfile", "FROM registry.access.redhat.com/hi/go@sha256:e02dc19c8bb988b8a3b04503aa1ae6bdd11e94ac94352fbc3622d3e5d9a82ee6\nUSER 0\nRUN groupadd --gid 1001 nonroot && useradd --uid 1000 --gid 1001 --create-home nonroot\nUSER nonroot\nCMD [\"sleep\",\"infinity\"]\n")
	s.project = map[string]any{
		"build":         map[string]any{"context": "../context", "dockerfile": "../context/Containerfile", "options": []string{"--memory=4g", "--jobs=1"}},
		"containerUser": "nonroot", "remoteUser": "nonroot", "updateRemoteUserUID": false,
		"workspaceFolder": "/workspace", "workspaceMount": "source=${localWorkspaceFolder},target=/workspace,type=bind",
		"containerEnv": map[string]any{"PROJECT_FACILITY": "preserved"}, "postStartCommand": "test \"$PROJECT_FACILITY\" = preserved && touch /home/nonroot/project-hook",
		"runArgs": []string{"--userns=keep-id", "--security-opt=no-new-privileges", "--security-opt=label=disable", "--cpus=2", "--memory=4g", "--pids-limit=512", "--label=devcorator.mount-system=" + s.prefix},
		"mounts": []any{"source=" + s.root + "/project,target=/protected/inner,type=bind,readonly",
			"source=" + s.root + "/service.sock,target=/run/mount-probe/service.sock,type=bind,readonly"},
		"features": map[string]any{"../../workspace/.devcontainer/features/project-facility": map[string]any{}},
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
	s.writeProfile(s.mounts)
}

func (s *system) writeProfile(mounts []any) {
	s.write(s.profile+"/devcontainer.json", map[string]any{"name": "synthetic mounts", "features": map[string]any{"./profile-facility": map[string]any{}}, "mounts": mounts})
}

func (s *system) arguments(operation, identity string, profiled bool) []string {
	args := []string{operation, "--workspace-folder", s.workspace, "--config", s.config,
		"--docker-path", "podman", "--docker-compose-path", "/usr/bin/false", "--log-level", "debug",
		"--additional-features", `{"../../workspace/.devcontainer/features/additional-facility":{}}`}

	if operation == "up" {
		args = append(args, "--id-label", "devcontainer.local_folder="+s.workspace, "--id-label", "devcontainer.config_file="+s.config,
			"--id-label", "devcorator.mount-case="+s.prefix+"-"+identity, "--no-lockfile")
	} else if operation == "build" {
		args = append(args, "--no-lockfile")
	}

	if profiled {
		args = append(args, "--overlay", s.profile)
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
	s.must(identity+"-name", "podman", "rename", result.ContainerID, s.prefix+"-"+identity)
	return result.ContainerID
}

func (s *system) positive() {
	before := s.inputs()
	id := s.up("profiled", true)
	s.must("installed-project", "podman", "exec", "--user", "nonroot", id, "sh", "-c", "test -f /home/nonroot/project-hook && test \"$PROJECT_FACILITY\" = preserved && test \"$(id -u)\" = 1000")
	s.must("installed-features", "podman", "exec", "--user", "nonroot", id, "sh", "-c", "test -f /usr/local/share/mount-facilities/project && test -f /usr/local/share/mount-facilities/profile && test -f /usr/local/share/mount-facilities/additional")
	out := s.must("read-only-bytes", "podman", "exec", "--user", "nonroot", id, "cat", "/proof-ro/payload")

	if string(out) != "synthetic-readonly-"+s.prefix+"\n" {
		s.t.Fatal("binding did not expose expected synthetic bytes")
	}

	_, diagnostic, err := s.run("read-only-denial", "podman", "exec", "--user", "nonroot", id, "sh", "-c", "printf changed > /proof-ro/payload")

	if err == nil || !strings.Contains(string(diagnostic), "Read-only file system") {
		s.t.Fatalf("expected mount enforcement, not owner/mode denial: %v %s", err, diagnostic)
	}

	s.must("writable-update", "podman", "exec", "--user", "nonroot", id, "sh", "-c", "printf writable-update > /proof-rw/payload")
	s.assertInputs(before)
	s.assertMounts(id, s.mounts)
}

func (s *system) inputs() map[string]string {
	result := map[string]string{}

	for _, directory := range []string{s.root + "/definition", s.workspace + "/.devcontainer", s.profile, s.root + "/config", s.root + "/readonly", s.root + "/project"} {
		err := filepath.WalkDir(directory, func(path string, entry os.DirEntry, err error) error {
			if err != nil || entry.IsDir() {
				return err
			}

			data, err := os.ReadFile(path)

			if err != nil {
				return err
			}

			result[path] = fmt.Sprintf("%x", sha256.Sum256(data))
			return nil
		})

		if err != nil {
			s.t.Fatal(err)
		}
	}

	return result
}

func (s *system) assertInputs(before map[string]string) {
	after := s.inputs()
	s.write(s.root+fmt.Sprintf("/inputs-%03d.json", s.sequence), map[string]any{"before": before, "after": after})

	if !reflect.DeepEqual(before, after) {
		s.t.Fatal("source definitions, Features, lock, settings or readonly source changed")
	}
}

type mount struct {
	Type, Source, Destination, Name string
	RW                              bool
}

type container struct {
	ID, Image string
	Mounts    []mount
	Config    struct {
		User   string
		Labels map[string]string
	}
	State struct{ Status string }
}

func (s *system) inspect(id string) container {
	data := s.must("subject-inspect", "podman", "inspect", id)
	var result []container

	if err := json.Unmarshal(data, &result); err != nil || len(result) != 1 || result[0].ID != id {
		s.t.Fatalf("invalid exact-ID observation: %s", data)
	}

	return result[0]
}

func (s *system) assertMounts(id string, declarations []any) {
	observed := s.inspect(id)
	expected := map[string]mount{
		"/run/mount-probe/service.sock": {Type: "bind", Source: s.root + "/service.sock", RW: false},
		"/workspace":                    {Type: "bind", Source: s.workspace, RW: true},
		"/protected/inner":              {Type: "bind", Source: s.root + "/project", RW: false},
		"/proof-ro":                     {Type: "bind", Source: s.root + "/readonly", RW: false},
		"/proof-rw":                     {Type: "bind", Source: s.root + "/writable", RW: true},
		"/proof-env":                    {Type: "bind", Source: s.root + "/environment", RW: false},
		"/proof-workspace":              {Type: "bind", Source: s.workspace + "/data", RW: false},
		"/proof-volume":                 {Type: "volume", Name: s.prefix + "-volume", RW: true},
		"/protected/inner/child":        {Type: "bind", Source: s.root + "/nested", RW: false},
	}

	if observed.Config.User != "nonroot" || observed.Config.Labels["devcontainer.local_folder"] != s.workspace || observed.Config.Labels["devcontainer.config_file"] != s.config {
		s.t.Fatalf("project user or original workspace/config identity lost: %+v", observed.Config)
	}

	for _, actual := range observed.Mounts {
		want, present := expected[actual.Destination]

		if !present || actual.Type != want.Type || actual.RW != want.RW || (want.Type == "bind" && actual.Source != want.Source) || (want.Type == "volume" && actual.Name != want.Name) {
			s.t.Fatalf("unexpected binding: %+v, expected %+v", actual, want)
		}

		delete(expected, actual.Destination)
	}

	if len(expected) != 0 {
		s.t.Fatalf("missing bindings: %+v (declarations: %+v)", expected, declarations)
	}
}

func (s *system) nativeConfig(mounts []any) {
	project := map[string]any{}

	for key, value := range s.project {
		project[key] = value
	}

	project["mounts"] = append(append([]any{}, s.project["mounts"].([]any)...), mounts...)
	// Native local Features must be children of the original workspace's .devcontainer directory.
	// This equivalent fixture has the same install behavior as the separate profile's Feature.
	project["features"] = map[string]any{"../../workspace/.devcontainer/features/project-facility": map[string]any{}, "../../workspace/.devcontainer/features/native-profile-facility": map[string]any{}}
	s.write(s.config, project)
}

func (s *system) nativeEquivalence() {
	for _, operation := range []string{"read-configuration", "build", "up"} {
		before := s.inputs()
		profiled := s.must("profiled-"+operation, s.binary, s.arguments(operation, "profiled", true)...)
		s.assertInputs(before)
		s.nativeConfig(s.mounts)
		native := s.must("native-"+operation, "devcontainer", s.arguments(operation, "native", false)...)
		s.write(s.config, s.project)
		s.assertInputs(before)

		if operation == "read-configuration" {
			var left, right struct{ Configuration map[string]any }

			if json.Unmarshal(profiled, &left) != nil || json.Unmarshal(native, &right) != nil {
				s.t.Fatal("invalid native configuration response")
			}

			for _, field := range []string{"mounts", "workspaceMount", "workspaceFolder", "containerUser", "remoteUser", "containerEnv", "postStartCommand"} {
				if !reflect.DeepEqual(left.Configuration[field], right.Configuration[field]) {
					s.t.Fatalf("native %s changed: %v != %v", field, left.Configuration[field], right.Configuration[field])
				}
			}
		} else if operation == "up" {
			var result struct {
				ContainerID string `json:"containerId"`
			}

			if json.Unmarshal(native, &result) != nil || len(result.ContainerID) != 64 {
				s.t.Fatalf("native up lacks exact ID: %s", native)
			}

			s.subjects["native"] = result.ContainerID
			s.write(s.root+"/subjects.json", s.subjects)
			s.must("native-name", "podman", "rename", result.ContainerID, s.prefix+"-native")
			s.assertMounts(result.ContainerID, s.mounts)
		}
	}

	// Literal relative sources remain literal and receive the same native rejection, not staging rebasing.
	relative := []any{"source=../relative-source,target=/relative,type=bind,readonly"}
	s.text(s.root+"/relative-source/payload", "not a staging source\n")
	s.writeProfile(relative)

	for _, operation := range []string{"read-configuration", "build", "up"} {
		left, _, leftErr := s.run("relative-profiled-"+operation, s.binary, s.arguments(operation, "relative-profiled", true)...)
		s.nativeConfig(relative)
		right, _, rightErr := s.run("relative-native-"+operation, "devcontainer", s.arguments(operation, "relative-native", false)...)
		s.write(s.config, s.project)

		if (leftErr == nil) != (rightErr == nil) || (operation != "up" && leftErr != nil) {
			s.t.Fatalf("relative %s differs from native: %v / %v", operation, leftErr, rightErr)
		}

		if operation == "up" && leftErr == nil {
			s.t.Fatal("expected native rejection of a literal relative bind source")
		}

		if operation == "read-configuration" && (!bytes.Contains(left, []byte("../relative-source")) || !bytes.Contains(right, []byte("../relative-source"))) {
			s.t.Fatal("literal relative source was changed")
		}
	}

	s.writeProfile(s.mounts)
}

func (s *system) subjectsState() []byte {
	data := s.must("engine-subjects", "podman", "ps", "-a", "--no-trunc", "--format", "{{.ID}} {{.State}}")
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	sort.Strings(lines)
	return []byte(strings.Join(lines, "\n"))
}

func (s *system) rejections() {
	s.must("stopped-conflict-subject", "podman", "stop", "--time", "10", s.subjects["profiled"])

	for _, target := range []string{"/workspace", "/", "/protected", "/protected/inner", "/run/mount-probe", "/run/mount-probe/service.sock", "/proof-ro"} {
		mounts := []any{"source=" + s.root + "/writable,target=" + target + ",type=bind"}

		if target == "/proof-ro" {
			mounts = append([]any{s.mounts[0]}, mounts...)
		}

		s.writeProfile(mounts)
		beforeInputs, beforeSubjects := s.inputs(), s.subjectsState()

		for _, operation := range []string{"up", "build", "read-configuration"} {
			args := s.arguments(operation, "profiled", true)

			if operation == "up" {
				args = append(args, "--remove-existing-container")
			}

			_, diagnostic, err := s.run("reject-"+operation, s.binary, args...)

			if err == nil || (!bytes.Contains(diagnostic, []byte("conflicts")) && !bytes.Contains(diagnostic, []byte("covers"))) {
				s.t.Fatalf("missing actionable no-effect rejection for %s: %v %s", target, err, diagnostic)
			}

			s.assertInputs(beforeInputs)

			if !bytes.Equal(beforeSubjects, s.subjectsState()) {
				s.t.Fatal("rejection created, started, removed or changed a subject")
			}
		}
	}

	for _, options := range []string{"", ",readonly,bind-propagation=rshared"} {
		s.writeProfile([]any{s.mounts[0], "source=" + s.root + "/readonly,target=/proof-ro,type=bind" + options})
		beforeInputs, beforeSubjects := s.inputs(), s.subjectsState()
		_, diagnostic, err := s.run("reject-access-options", s.binary, s.arguments("up", "profiled", true)...)

		if err == nil || !bytes.Contains(diagnostic, []byte("conflicts")) {
			s.t.Fatalf("incompatible access/options accepted: %v %s", err, diagnostic)
		}

		s.assertInputs(beforeInputs)

		if !bytes.Equal(beforeSubjects, s.subjectsState()) {
			s.t.Fatal("access/options rejection changed subjects")
		}
	}

	s.writeProfile(s.mounts)
}

func (s *system) reuse() {
	id := s.subjects["profiled"]
	before := s.inspect(id)
	s.text(s.root+"/changed/payload", "fresh-only\n")
	changed := append(append([]any{}, s.mounts...), "source="+s.root+"/changed,target=/proof-changed,type=bind,readonly")
	s.writeProfile(changed)
	data, warning, err := s.run("profiled-reuse", s.binary, s.arguments("up", "profiled", true)...)
	var result struct {
		ContainerID string `json:"containerId"`
	}

	if err != nil || !bytes.Contains(warning, []byte("runtime mounts are not updated")) {
		s.t.Fatalf("reuse must report no retrofit: %v %s", err, warning)
	}

	if json.Unmarshal(data, &result) != nil || result.ContainerID != id {
		s.t.Fatal("profiled reuse changed returned identity")
	}

	after := s.inspect(id)

	if !reflect.DeepEqual(before.Mounts, after.Mounts) || before.ID != after.ID {
		s.t.Fatal("profiled reuse retrofitted mounts or changed ID")
	}

	s.must("reuse-no-new-binding", "podman", "exec", id, "test", "!", "-e", "/proof-changed/payload")
	nativeBefore := s.inspect(s.subjects["native"])
	s.nativeConfig(changed)
	data = s.must("native-reuse", "devcontainer", s.arguments("up", "native", false)...)

	if json.Unmarshal(data, &result) != nil || result.ContainerID != s.subjects["native"] {
		s.t.Fatal("native reuse changed identity")
	}

	if !reflect.DeepEqual(nativeBefore.Mounts, s.inspect(result.ContainerID).Mounts) {
		s.t.Fatal("native reuse retrofitted mounts")
	}

	s.must("native-no-new-binding", "podman", "exec", result.ContainerID, "test", "!", "-e", "/proof-changed/payload")
	s.write(s.config, s.project)
	fresh := s.up("fresh", true)
	s.must("fresh-new-binding", "podman", "exec", fresh, "sh", "-c", "test \"$(cat /proof-changed/payload)\" = fresh-only && test -f /usr/local/share/mount-facilities/profile")
	s.writeProfile(s.mounts)
}

func (s *system) runtimeOnly() {
	image := s.inspect(s.subjects["profiled"]).Image
	s.must("image-inspect", "podman", "image", "inspect", image)
	id := strings.TrimSpace(string(s.must("unmounted-create", "podman", "create", "--name", s.prefix+"-unmounted", "--label", "devcorator.mount-system="+s.prefix,
		"--userns=keep-id", "--security-opt=no-new-privileges", "--security-opt=label=disable", "--cpus=2", "--memory=4g", "--pids-limit=512", image, "sleep", "infinity")))
	s.subjects["unmounted"] = id
	s.write(s.root+"/subjects.json", s.subjects)

	if len(s.inspect(id).Mounts) != 0 {
		s.t.Fatal("unmounted image comparator unexpectedly has mounts")
	}

	s.must("unmounted-start", "podman", "start", id)
	s.must("unmounted-absence", "podman", "exec", id, "sh", "-c", "test ! -e /proof-ro/payload && test ! -e /proof-rw/payload && test ! -e /proof-env/payload && test -f /usr/local/share/mount-facilities/profile")
	archive := s.root + "/image.tar"
	s.must("image-save", "podman", "save", "--format", "docker-archive", "--output", archive, image)
	file, err := os.Open(archive)

	if err != nil {
		s.t.Fatal(err)
	}

	defer file.Close()
	reader := tar.NewReader(file)
	layers := 0

	for {
		header, err := reader.Next()

		if err == io.EOF {
			break
		}

		if err != nil {
			s.t.Fatal(err)
		}

		if strings.HasSuffix(header.Name, "/layer.tar") {
			layers++
			assertNoPayload(s.t, reader, []byte(s.prefix))
		}
	}

	if layers == 0 {
		s.t.Fatal("no inspectable image layers")
	}

	s.write(s.root+"/image-exclusion.json", map[string]any{"image": image, "layers": layers, "payloadMarker": s.prefix, "found": false})
}

func assertNoPayload(t *testing.T, reader io.Reader, marker []byte) {
	t.Helper()
	buffer := make([]byte, 1024*1024)
	var overlap []byte

	for {
		n, err := reader.Read(buffer)
		data := append(overlap, buffer[:n]...)

		if bytes.Contains(data, marker) {
			t.Fatal("synthetic source marker copied into an image layer")
		}

		if err == io.EOF {
			return
		}

		if err != nil {
			t.Fatal(err)
		}

		keep := len(marker) - 1

		if keep > len(data) {
			keep = len(data)
		}

		overlap = append([]byte{}, data[len(data)-keep:]...)
	}
}
