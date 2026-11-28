package workspacelifecycle_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/jonathan-tyler/devcorator/tests/internal/labtest"
)

func TestMain(m *testing.M) { labtest.Main(m) }

type target struct {
	ID, Name, State, WorkspaceFolder string
	ConfigFile                       *string
}

type inspected struct {
	ID, Name string
	State    struct {
		Status, StartedAt, FinishedAt string
		Running                       bool
		ExitCode                      int
	}
	Config struct{ Labels map[string]string }
	Mounts []struct {
		Type, Name, Source, Destination string
		RW                              bool
	}
}

type scene struct {
	*labtest.Lab
	binary, image, volume, network string
	running, stopped               string
	ids                            []string
	sequence                       int
	resources                      map[string]string
	runningBefore, stoppedBefore   inspected
	volumeCreated, networkCreated  bool
	volumeData                     map[string]string
}

func TestWorkspaceLifecycle(t *testing.T) {
	l := labtest.Open(t, os.Getenv("LIFECYCLE_OUTPUT"), os.Getenv("LIFECYCLE_OWNER"))

	labtest.Must(t, os.Mkdir(l.Dir, 0700))
	l.ProtectRepository()

	binary := l.Binary("")
	image := "localhost/" + l.Owner + ":latest"
	alias := "localhost/" + l.Owner + "-alias:latest"
	tagFilter := func(tag string) []string {
		return []string{"images", "-q", "--no-trunc", "--filter", "reference=" + tag}
	}

	l.Run("engine-version", "podman", "version")
	l.Equal(strings.TrimSpace(l.Run("rootless", "podman", "info", "--format", "{{.Host.Security.Rootless}}")), "true")
	l.Run("cli-version", "devcontainer", "--version")
	l.Equal(l.Run("initial-fixture-tag", "podman", tagFilter(image)...), "")
	l.Equal(l.Run("initial-fixture-alias", "podman", tagFilter(alias)...), "")

	t.Cleanup(func() {
		fixtureID := l.Cleanup("podman", tagFilter(image)...)
		aliasID := l.Cleanup("podman", tagFilter(alias)...)

		if fixtureID == "" && aliasID == "" {
			return
		}

		// Omitting the explicit tag would remove other names on the same image.
		if fixtureID != "" {
			l.Cleanup("podman", "image", "untag", fixtureID, image)
		}

		remaining := l.Cleanup("podman", tagFilter(image)...)
		survivingAlias := l.Cleanup("podman", tagFilter(alias)...)

		if aliasID != "" && survivingAlias == aliasID {
			l.Cleanup("podman", "image", "untag", aliasID, alias)
		}

		finalAlias := l.Cleanup("podman", tagFilter(alias)...)

		l.JSON("image-cleanup.json", map[string]string{
			"removedTag": image, "originalImageID": fixtureID, "remainingTagImageID": remaining,
			"alias": alias, "aliasBefore": aliasID, "aliasAfterTagRemoval": survivingAlias, "aliasAfterOwnCleanup": finalAlias,
		})
		l.Equal(remaining, "")
		l.Equal(survivingAlias, aliasID)
		l.Equal(finalAlias, "")
	})

	l.Run("fixture-build", "podman", "build", "--jobs=1", "--memory=512m", "--tag", image, "tests/profile-runtime/fixture")
	l.Run("fixture-image", "podman", "image", "inspect", image)
	l.Run("fixture-alias", "podman", "image", "tag", image, alias)
	fixtureID := l.Run("fixture-tag-id", "podman", tagFilter(image)...)

	l.Equal(len(strings.TrimSpace(fixtureID)) > 0, true)
	l.Equal(l.Run("fixture-alias-id", "podman", tagFilter(alias)...), fixtureID)

	for _, test := range []struct {
		name string
		run  func(*scene)
	}{
		{"Inventory", inventory},
		{"Overlapping", overlapping},
		{"Selectors", selectors},
		{"Actions", actions},
		{"Exec", execute},
		{"Terminal", terminal},
		{"Providers", providers},
	} {
		t.Run(test.name, func(t *testing.T) {
			child := *l.With(t)

			child.Dir = l.Path(test.name)
			child.Owner += "-" + strings.ToLower(test.name)
			labtest.Must(t, os.Mkdir(child.Dir, 0700))

			s := &scene{Lab: &child, binary: binary, image: image, volume: child.Owner + "-data", network: child.Owner + "-network"}

			s.prepare()
			test.run(s)
		})
	}
}

func (s *scene) name(label string) string {
	s.sequence++
	return fmt.Sprintf("%03d-%s", s.sequence, label)
}

func (s *scene) engine(label string, args ...string) string {
	return s.Run(s.name(label), "podman", args...)
}

func (s *scene) command(label, cwd string, args ...string) (string, string, error) {
	l := *s.Lab

	l.Repo = cwd
	s.T.Logf("%s: caller=%q argv=%q", label, cwd, args)
	return l.Command(labtest.Context(), s.name(label), s.binary, args...)
}

func (s *scene) ok(label, cwd string, args ...string) string {
	s.T.Helper()
	out, diagnostics, err := s.command(label, cwd, args...)

	if err != nil {
		s.T.Fatalf("%s: %v stdout=%q stderr=%q", label, err, out, diagnostics)
	}

	for _, unexpected := range []string{"Select overlay profile", "Select project", "warning: reusing"} {
		if strings.Contains(out+diagnostics, unexpected) {
			s.T.Fatalf("existing-container operation emitted %q", unexpected)
		}
	}

	return out
}

func (s *scene) reject(label, cwd string, args ...string) string {
	s.T.Helper()
	before := s.states()
	out, diagnostics, err := s.command(label, cwd, args...)

	if err == nil || out != "" || diagnostics == "" {
		s.T.Fatalf("%s: expected actionable rejection, got %v stdout=%q stderr=%q", label, err, out, diagnostics)
	}

	s.Equal(s.states(), before)
	s.preserved(label)
	return diagnostics
}

func (s *scene) inspect(id string) inspected {
	records := labtest.Decode[[]inspected](s.T, []byte(s.engine("inspect", "inspect", id)))
	s.Equal(len(records), 1)
	s.Equal(records[0].ID, id)
	return records[0]
}

func (s *scene) remember(id string) string {
	s.Equal(len(id), 64)

	for _, known := range s.ids {
		if known == id {
			s.T.Fatalf("fixture creation reused %s; supply distinct canonical identity labels", id)
		}
	}

	s.ids = append(s.ids, id)

	record := s.inspect(id)

	s.Equal(record.Config.Labels["devcorator.lifecycle-proof"], s.Owner)

	for _, mount := range record.Mounts {
		if strings.Contains(mount.Source, "podman.sock") || strings.Contains(mount.Destination, "podman.sock") {
			s.T.Fatal("target unexpectedly has an engine socket")
		}
	}

	s.T.Logf("owned subject: id=%s name=%s state=%s labels=%v", id, record.Name, record.State.Status, record.Config.Labels)
	return id
}

func (s *scene) raw(name, workspace, config string, labels map[string]string, extra ...string) string {
	args := []string{"run", "-d", "--name", s.Owner + "-" + name,
		"--memory=128m", "--cpus=0.25", "--pids-limit=64", "--security-opt=no-new-privileges",
		"--network", s.network, "--volume", s.volume + ":/data",
		"--label", "devcorator.lifecycle-proof=" + s.Owner}

	if workspace != "" {
		args = append(args, "--label", "devcontainer.local_folder="+workspace)
	}

	if config != "" {
		args = append(args, "--label", "devcontainer.config_file="+config)
	}

	for key, value := range labels {
		args = append(args, "--label", key+"="+value)
	}

	args = append(args, extra...)
	args = append(args, s.image, "sleep", "infinity")

	id := s.remember(strings.TrimSpace(s.engine("create-"+name, args...)))

	s.engine("mark-"+name, "exec", id, "sh", "-c", "printf '%s' \"$1\" > /tmp/exact-id", "sh", id)

	data := "retained subject bytes " + id

	s.engine("data-"+name, "exec", id, "sh", "-c", "printf '%s' \"$2\" > /data/\"$1\"", "sh", id, data)
	s.volumeData[id] = data
	return id
}

func (s *scene) prepare() {
	s.volumeData = map[string]string{}

	for _, name := range []string{"tmp", "settings", "docker", "workspace a/nested", "workspace b"} {
		labtest.Must(s.T, os.MkdirAll(s.Path(name), 0700))
	}

	s.Setenv("TMPDIR", s.Path("tmp"))
	s.Setenv("XDG_CONFIG_HOME", s.Path("settings"))
	s.Setenv("DOCKER_CONFIG", s.Path("docker"))
	s.Setenv("REGISTRY_AUTH_FILE", s.Path("auth.json"))
	s.Write("auth.json", []byte("{}\n"), 0600)
	s.JSON("settings/devcorator/config.jsonc", map[string]string{"dockerPath": "podman", "dockerComposePath": "/usr/bin/false", "overlayProfilesDirectory": s.Path("absent-profiles")})
	s.T.Cleanup(s.dispose)
	s.engine("volume-create", "volume", "create", "--label", "devcorator.lifecycle-proof="+s.Owner, s.volume)
	s.volumeCreated = true
	s.engine("network-create", "network", "create", "--label", "devcorator.lifecycle-proof="+s.Owner, s.network)
	s.networkCreated = true
	s.running = s.raw("unrelated-running", "", "", nil)
	s.stopped = s.raw("unrelated-stopped", "", "", nil)
	s.engine("stop-sentinel", "stop", "--time=1", s.stopped)
	s.engine("data-write", "exec", s.running, "sh", "-c", "printf 'retained volume bytes\\n' > /data/sentinel")
	s.runningBefore = s.inspect(s.running)
	s.stoppedBefore = s.inspect(s.stopped)
	s.resources = s.resourceIdentities()
	s.JSON("resources.before.json", s.resources)
	s.preserved("initial")
}

func (s *scene) states() map[string]string {
	result := map[string]string{}

	for _, id := range s.ids {
		ids := strings.TrimSpace(s.engine("exists", "ps", "-aq", "--no-trunc", "--filter", "id="+id))

		if ids == "" {
			result[id] = "absent"
		} else {
			result[id] = s.inspect(id).State.Status
		}
	}

	return result
}

func (s *scene) preserved(label string) {
	s.Equal(s.inspect(s.running), s.runningBefore)
	s.Equal(s.inspect(s.stopped), s.stoppedBefore)
	s.Equal(s.engine(label+"-data", "exec", s.running, "cat", "/data/sentinel"), "retained volume bytes\n")
	marker := s.name(label + "-stopped-data")
	s.engine(label+"-stopped-copy", "cp", s.stopped+":/tmp/exact-id", s.Path(marker))
	s.Equal(string(s.Read(marker)), s.stopped)

	for id, data := range s.volumeData {
		s.Equal(s.engine(label+"-subject-data", "exec", s.running, "cat", "/data/"+id), data)
	}

	current := s.resourceIdentities()
	s.JSON(label+"-resources.json", current)
	s.Equal(current, s.resources)
}

func (s *scene) resourceIdentities() map[string]string {
	return map[string]string{
		"volume":  strings.TrimSpace(s.engine("volume-identity", "volume", "inspect", "--format", "{{.Name}} {{.CreatedAt}} {{.Mountpoint}} {{.Driver}}", s.volume)),
		"network": strings.TrimSpace(s.engine("network-identity", "network", "inspect", "--format", "{{.ID}}", s.network)),
		"image":   strings.TrimSpace(s.engine("image-identity", "image", "inspect", "--format", "{{.Id}}", s.image)),
	}
}

func (s *scene) dispose() {
	// A failed native startup may have created an owned ID before returning its result.
	discovered := strings.Fields(s.Cleanup("podman", "ps", "-aq", "--no-trunc", "--filter", "label=devcorator.lifecycle-proof="+s.Owner))

	for _, id := range discovered {
		known := false

		for _, recorded := range s.ids {
			known = known || recorded == id
		}

		if !known {
			s.ids = append(s.ids, id)
		}
	}

	// Disposition is separate from product assertions; inspect ownership before every removal.
	for _, id := range s.ids {
		present := s.Cleanup("podman", "ps", "-aq", "--no-trunc", "--filter", "id="+id)

		if present == "" {
			continue
		}

		records := labtest.Decode[[]inspected](s.T, []byte(s.Cleanup("podman", "inspect", id)))

		if len(records) != 1 || records[0].ID != id || records[0].Config.Labels["devcorator.lifecycle-proof"] != s.Owner {
			s.T.Errorf("refusing disposal: ownership changed for %s", id)
			continue
		}

		s.Cleanup("podman", "rm", "-f", id)
		s.Equal(s.Cleanup("podman", "ps", "-aq", "--no-trunc", "--filter", "id="+id), "")
		s.T.Logf("disposed owned target %s", id)
	}

	if s.volumeCreated {
		s.disposeResource("volume", s.volume)
	}

	if s.networkCreated {
		s.disposeResource("network", s.network)
	}
	s.JSON("disposition.json", map[string]any{"ownedContainerIDs": s.ids, "removedVolume": s.volume, "removedNetwork": s.network})
}

func (s *scene) disposeResource(kind, name string) {
	label := s.Cleanup("podman", kind, "inspect", "--format", `{{index .Labels "devcorator.lifecycle-proof"}}`, name)

	if label != s.Owner {
		s.T.Errorf("refusing disposal: %s %s ownership changed", kind, name)
		return
	}

	if s.resources != nil {
		format := "{{.ID}}"

		if kind == "volume" {
			format = "{{.Name}} {{.CreatedAt}} {{.Mountpoint}} {{.Driver}}"
		}

		identity := s.Cleanup("podman", kind, "inspect", "--format", format, name)

		if identity != s.resources[kind] {
			s.T.Errorf("refusing disposal: %s %s identity changed", kind, name)
			return
		}
	}

	s.Cleanup("podman", kind, "rm", name)
	s.Equal(s.Cleanup("podman", kind, "ls", "--filter", "label=devcorator.lifecycle-proof="+s.Owner, "--format", "{{.Name}}"), "")
}

func (s *scene) project(name string) (string, string) {
	workspace := s.Path(name)
	config := filepath.Join(workspace, ".devcontainer/devcontainer.json")

	s.JSON(name+"/.devcontainer/devcontainer.json", map[string]any{
		"name": "Same display name", "image": s.image,
		"workspaceFolder": "${localWorkspaceFolder}",
		"workspaceMount":  "source=${localWorkspaceFolder},target=${localWorkspaceFolder},type=bind",
		"containerUser":   "nonroot", "remoteUser": "nonroot", "updateRemoteUserUID": false,
		"runArgs": []string{"--name=${localEnv:LIFECYCLE_SUBJECT}",
			"--label=devcorator.lifecycle-proof=" + s.Owner, "--memory=128m", "--cpus=0.25", "--pids-limit=64", "--security-opt=label=disable"},
	})

	s.JSON(name+"/.devcontainer/devcontainer-lock.json", map[string]any{"features": map[string]any{}})
	s.Write(name+"/source-sentinel", []byte("retain workspace source\n"), 0600)
	protected := []string{filepath.Join(workspace, ".devcontainer"), filepath.Join(workspace, "source-sentinel")}
	before := s.Snapshot(protected...)

	s.JSON(strings.ReplaceAll(name, " ", "-")+"-source.before.json", before)

	s.T.Cleanup(func() {
		after := s.Snapshot(protected...)

		s.JSON(strings.ReplaceAll(name, " ", "-")+"-source.after.json", after)
		s.Equal(after, before)
	})

	return workspace, config
}

func (s *scene) start(label, program, workspace, config string, extra ...string) string {
	s.Setenv("LIFECYCLE_SUBJECT", s.Owner+"-"+label)

	args := []string{"up", "--workspace-folder", workspace, "--config", config,
		"--docker-path", "podman", "--docker-compose-path", "/usr/bin/false", "--mount-workspace-git-root=false"}

	if program == "devcontainer" {
		args = append(args, "--no-lockfile")
	}

	args = append(args, extra...)

	result := labtest.Decode[struct{ Outcome, ContainerID string }](s.T, []byte(s.Run(s.name(label), program, args...)))

	s.Equal(result.Outcome, "success")

	id := s.remember(result.ContainerID)

	s.engine("mark-native", "exec", id, "sh", "-c", "printf '%s' \"$1\" > /tmp/exact-id", "sh", id)
	return id
}

func (s *scene) listed(label, cwd string, all bool, want ...string) []target {
	args := []string{"list", "--json"}

	if all {
		args = append(args, "--all")
	}

	out := s.ok(label, cwd, args...)
	schema := labtest.Decode[[]map[string]any](s.T, []byte(out))

	for _, record := range schema {
		for _, key := range []string{"id", "name", "state", "workspaceFolder"} {
			if _, ok := record[key].(string); !ok {
				s.T.Fatalf("list field %s is not a string: %v", key, record)
			}
		}

		config, present := record["configFile"]
		_, stringConfig := config.(string)

		if !present || (config != nil && !stringConfig) {
			s.T.Fatalf("list configFile must be present and string-or-null: %v", record)
		}
	}

	records := labtest.Decode[[]target](s.T, []byte(out))
	ids := []string{}

	for _, record := range records {
		independent := s.inspect(record.ID)

		ids = append(ids, record.ID)
		s.Equal(record.WorkspaceFolder, cwd)
		s.Equal(record.Name, strings.TrimPrefix(independent.Name, "/"))
		s.Equal(record.State, independent.State.Status)
		table := s.ok(label+"-table", cwd, "list", "--all")

		for _, field := range []string{record.ID, record.Name, record.State, record.WorkspaceFolder} {
			s.Contains(table, field)
		}
	}

	sort.Strings(ids)
	sort.Strings(want)
	s.Equal(strings.Join(ids, ","), strings.Join(want, ","))

	if len(want) == 0 {
		s.Equal(strings.TrimSpace(out), "[]")
	}

	return records
}

func inventory(s *scene) {
	a, config := s.project("workspace a")
	b, other := s.project("workspace b")
	s.JSON("profile/devcontainer.json", map[string]any{"features": map[string]any{}})
	protected := s.Snapshot(a, b, s.Path("profile"), s.Path("settings"))

	s.T.Cleanup(func() { s.Equal(s.Snapshot(a, b, s.Path("profile"), s.Path("settings")), protected) })

	native := s.start("native", "devcontainer", a, config)
	wrapped := s.start("wrapped", s.binary, b, other, "--overlay", s.Path("profile"))

	// Native workspace-only lookup can reuse a wrapped subject; specify both canonical labels.
	shared := s.start("native-shared-config", "devcontainer", b, config,
		"--id-label", "devcontainer.local_folder="+b, "--id-label", "devcontainer.config_file="+config)

	missing := s.raw("missing-config", a, "", nil)
	stopped := s.raw("stopped", a, config, nil)
	s.engine("fixture-stop", "stop", "--time=1", stopped)
	s.raw("no-primary", "", config, map[string]string{"devcorator.effective-config": other},
		"--mount", "type=bind,source="+a+",target=/workspaces/incidental", "--workdir", "/workspaces/incidental")
	s.listed("nested-empty", a+"/nested", true)
	s.raw("effective-only", a+"/nested", config, map[string]string{"devcorator.effective-config": config})

	records := s.listed("running", a, false, native, missing)

	for _, record := range records {
		if record.ID == missing {
			s.Equal(record.ConfigFile, (*string)(nil))
		} else {
			s.Equal(*record.ConfigFile, config)
		}
	}

	s.listed("all", a, true, native, missing, stopped)
	s.listed("wrapped-and-shared-config", b, false, wrapped, shared)
	s.listed("empty-cwd", s.Dir, true)
	nested := s.listed("nested-cwd", a+"/nested", true, s.ids[len(s.ids)-1])
	s.Equal(nested[0].ConfigFile, (*string)(nil))
	explicit := labtest.Decode[[]target](s.T, []byte(s.ok("explicit-other", a, "list", "--json", "--workspace-folder", "../workspace b")))
	s.Equal(len(explicit), 2)

	for _, record := range explicit {
		if record.ID == wrapped {
			s.Equal(*record.ConfigFile, other)
		} else {
			s.Equal(record.ID, shared)
			s.Equal(*record.ConfigFile, config)
		}
	}

	s.preserved("inventory")
}

func selectors(s *scene) {
	a, config := s.project("workspace a")
	b := s.Path("workspace b")
	first := s.raw("duplicate-one", a, config, nil)
	second := s.raw("duplicate-two", a, config, nil)
	other := s.raw("other-workspace", b, config, nil)
	missing := s.raw("missing-config", b, "", nil)
	invalid := s.raw("no-primary", "", config, nil)
	contradictory := s.raw("contradictory", b, config, map[string]string{"devcorator.source-config": s.Path("wrong.json")})

	s.listed("duplicates", a, false, first, second)
	s.reject("ambiguous-labels", a, "stop")
	s.reject("config-across-workspaces", a, "stop", "--config", config)
	s.reject("workspace-mismatch", a, "down", "--container-id", second, "--workspace-folder", b)
	s.reject("config-mismatch", a, "stop", "--container-id", second, "--config", "wrong.json")
	s.reject("missing-required-config", a, "stop", "--container-id", missing, "--config", config)
	s.reject("missing-primary", a, "down", "--container-id", invalid)
	s.reject("contradictory-metadata", a, "down", "--container-id", contradictory)
	s.reject("repeated-config", a, "down", "--container-id", first, "--config", config, "--override-config", "wrong.json")
	s.ok("matching-intersection", a, "stop", "--container-id", other, "--config", ".devcontainer/devcontainer.json", "--workspace-folder", "../workspace b")
	s.Equal(s.inspect(other).State.Status, "exited")
	s.preserved("intersection")
	s.reject("unknown-config-not-automatic", b, "stop")
	s.ok("deliberate-unknown-config", a, "stop", "--container-id", missing, "--workspace-folder", b)
	s.Equal(s.inspect(missing).State.Status, "exited")
	s.preserved("unknown-config")
}

func actions(s *scene) {
	a, config := s.project("workspace a")
	id := s.raw("selected", a, config, nil)
	initial := s.states()
	s.ok("automatic-stop", a, "stop")
	initial[id] = "exited"
	s.Equal(s.states(), initial)
	s.preserved("stop")
	before := s.inspect(id)
	s.Contains(s.ok("stopped-noop", a, "stop", "--container-id", id), "already stopped; unchanged")
	s.Equal(s.inspect(id), before)
	s.reject("automatic-stopped-excluded", a, "stop")
	s.ok("down-stopped", a, "down", "--container-id", id)
	initial[id] = "absent"
	s.Equal(s.states(), initial)
	s.preserved("down-stopped")
	running := s.raw("selected-running", a, config, nil)
	initial = s.states()
	s.ok("down-running", a, "down", "--container-id", running)
	initial[running] = "absent"
	s.Equal(s.states(), initial)
	s.preserved("down-running")
}

func execute(s *scene) {
	a, config := s.project("workspace a")
	first := s.start("native", "devcontainer", a, config)
	command := []string{"exec", "--", "sh", "-c", "cat /tmp/exact-id; printf '\\n'; printf '%s\\n' \"$@\"", "sh", "--config", "child value", "", "--pick"}

	s.Equal(s.ok("direct", a, command...), first+"\n--config\nchild value\n\n--pick\n")
	s.reject("single-nonterminal-opt-in", a, "exec", "--pick", "cat", "/tmp/exact-id")
	s.optedInExec("single-opt-in", a, first)

	second := s.raw("duplicate", a, config, s.inspect(first).Config.Labels)

	s.reject("ambiguous-exec", a, "exec", "true")
	s.Equal(strings.TrimSpace(s.ok("explicit", a, "exec", "--container-id", second, "cat", "/tmp/exact-id")), second)
	s.reject("explicit-nonterminal-opt-in", a, "exec", "--pick", "--container-id", second, "cat", "/tmp/exact-id")
	s.optedInExec("explicit-opt-in", a, second, "--container-id", second)
	out, diagnostics, err := s.command("child-exit", a, "exec", "--container-id", second, "sh", "-c", "printf 'child-out'; printf 'child-err' >&2; exit 27")

	if err == nil || !strings.Contains(err.Error(), "exit status 27") || out != "child-out" {
		s.T.Fatalf("child status/stdout: %v %q", err, out)
	}

	s.Contains(diagnostics, "child-err")
	s.streams(a, second)
	s.tty(a, second)
	s.engine("stop-exec-subject", "stop", "--time=1", second)
	s.reject("stopped-exec", a, "exec", "--container-id", second, "true")
	s.reject("missing-exec", a, "exec", "--container-id", strings.Repeat("0", 64), "true")
	s.reject("missing-command", a, "exec", "--container-id", first)
	s.preserved("exec")
}

func providers(s *scene) {
	a, config := s.project("workspace a")
	id := s.raw("selected", a, config, nil)
	remote, err := exec.LookPath("podman-remote")

	labtest.Must(s.T, err)
	labtest.Must(s.T, os.Symlink(remote, filepath.Join(a, "engine")))
	l := *s.Lab
	l.Repo = a
	l.Setenv("PATH", "")
	s.JSON("settings/devcorator/config.jsonc", map[string]string{"dockerPath": remote, "dockerComposePath": "/usr/bin/false"})
	out, _, err := l.Command(labtest.Context(), "configured-without-cli", s.binary, "list", "--json")

	labtest.Must(s.T, err)
	records := labtest.Decode[[]target](s.T, []byte(out))
	s.Equal(len(records), 1)
	s.Equal(records[0].ID, id)
	s.JSON("settings/devcorator/config.jsonc", map[string]string{"dockerPath": "/absent/configured-engine"})

	for _, action := range []string{"stop", "down"} {
		_, _, err := l.Command(labtest.Context(), action+"-explicit-provider", s.binary, action, "--docker-path", "./engine", "--container-id", id)
		labtest.Must(s.T, err)
		s.preserved(action + "-without-cli")
	}

	s.Equal(s.states()[id], "absent")
	out, diagnostics, err := l.Command(labtest.Context(), "exec-needs-cli", s.binary, "exec", "--docker-path", "./engine", "--container-id", s.running, "true")

	if err == nil || out != "" {
		s.T.Fatal("exec unexpectedly bypassed native admission")
	}

	s.Contains(diagnostics, "devcontainer")
	s.preserved("exec-admission")
}
