package main_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/creack/pty"
)

type engineContainer struct {
	ID      string `json:"Id"`
	Created string
	Config  struct{ Labels map[string]string }
	State   struct{ Status string }
}

type engineScenario struct {
	Before     []engineContainer
	After      []engineContainer
	Fail       bool
	FailBefore bool
	FailAfter  bool
}

func controlledEngine() int {
	data, _ := os.ReadFile(os.Getenv("ENGINE_SCENARIO"))
	var scenario engineScenario
	_ = json.Unmarshal(data, &scenario)
	log, err := os.OpenFile(os.Getenv("ENGINE_LOG"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)

	if err != nil {
		return 91
	}

	_, _ = fmt.Fprintln(log, strings.Join(os.Args[1:], "|"))
	_ = log.Close()

	phase, _ := os.ReadFile(os.Getenv("ENGINE_PHASE"))

	if scenario.Fail || (scenario.FailBefore && os.Args[1] == "ps" && len(os.Args) > 2 && os.Args[2] == "-aq") || (scenario.FailAfter && string(phase) == "after") {
		return 92
	}

	containers := scenario.Before

	if phase, _ := os.ReadFile(os.Getenv("ENGINE_PHASE")); string(phase) == "after" {
		containers = scenario.After
	}

	switch os.Args[1] {
	case "info":
		fmt.Println("true amd64")
	case "ps":
		for _, container := range containers {
			matches := true

			for _, argument := range os.Args[2:] {
				if strings.HasPrefix(argument, "label=") {
					key, value, _ := strings.Cut(strings.TrimPrefix(argument, "label="), "=")
					matches = matches && container.Config.Labels[key] == value
				}
			}

			if matches {
				fmt.Println(container.ID)
			}
		}
	case "inspect":
		var selected []engineContainer

		for _, id := range os.Args[2:] {
			found := false

			for _, container := range containers {
				if container.ID == id {
					selected = append(selected, container)
					found = true
				}
			}

			if !found {
				return 93
			}
		}

		_ = json.NewEncoder(os.Stdout).Encode(selected)
	case "rm":
		if len(os.Args) != 4 || os.Args[2] != "-f" {
			return 95
		}
	default:
		return 94
	}

	return 0
}

func controlledUp(t *testing.T, binary string, options ...string) (*exec.Cmd, string, string) {
	t.Helper()
	args := append([]string{"up"}, options...)
	command, observation := controlledCommand(t, binary, args...)
	projectFile(t, command.Dir, ".devcontainer.json", `{"image":"synthetic","workspaceFolder":"/other/path","name":"not identity","mounts":["source=incidental,target=/incidental,type=bind"]}`)
	projectFile(t, command.Dir, "profile/devcontainer.json", `{"name":"private name","features":{"example.test/features/selected:1":{}}}`)
	projectFile(t, command.Dir, ".devcontainer-lock.json", `{"features":{}}`)
	projectFile(t, command.Dir, "unrelated-sentinel", "preserve workspace bytes")

	bin := strings.TrimPrefix(command.Env[0], "PATH=")
	endpoint, err := os.Executable()

	if err != nil {
		t.Fatal(err)
	}

	engine := filepath.Join(bin, "engine")

	if err := os.Symlink(endpoint, engine); err != nil {
		t.Fatal(err)
	}

	state := filepath.Join(t.TempDir(), "state.json")
	command.Args = append(command.Args, "--docker-path", engine)
	command.Env = append(command.Env, "ENGINE_SCENARIO="+state, "ENGINE_PHASE="+filepath.Join(t.TempDir(), "phase"), "ENGINE_LOG="+state+".log", "TMPDIR="+t.TempDir())
	return command, observation, state
}

func TestNativeUpOutcomeCorrelation(t *testing.T) {
	binary := forwardingBinary(t)

	for _, name := range []string{
		"native running", "native stopped", "same profile", "different profile", "changed content", "changed mounts", "legacy", "explicit labels", "conflicting explicit labels",
		"fresh", "unrelated workspace", "different config", "duplicate returned second", "duplicate returned fresh", "replacement", "legacy replacement",
		"missing post state", "drifting labels", "incomplete before", "unavailable after", "unknown returned identity", "malformed native output", "error native output", "native failure", "known identity conflict", "known binding conflict", "explicit ignores inferred identity",
		"exact before legacy", "legacy behind other config", "legacy replacement false", "removing candidate", "profile override identity", "synthetic profile",
	} {
		t.Run(name, func(t *testing.T) {
			command, observation, state := controlledUp(t, binary, "--overlay", "./profile")
			config := filepath.Join(command.Dir, ".devcontainer.json")
			container := nativeState("controlled-container", command.Dir, config, "running")
			scenario := engineScenario{Before: []engineContainer{container}, After: []engineContainer{container}}
			want := "reused"
			exitCode := 0
			output := "{\"outcome\":\"success\",\"containerId\":\"controlled-container\"}\n"

			switch name {
			case "native stopped":
				scenario.Before[0].State.Status = "exited"
			case "same profile", "different profile":
				scenario.Before[0].Config.Labels["devcorator.overlay_profile_folder"] = filepath.Join(command.Dir, "profile")

				if name == "different profile" {
					scenario.Before[0].Config.Labels["devcorator.overlay_profile_folder"] = "/another/profile"
				}
			case "changed content":
				projectFile(t, command.Dir, "profile/devcontainer.json", `{"features":{"example.test/features/changed:2":true}}`)
			case "changed mounts":
				projectFile(t, command.Dir, "profile/devcontainer.json", `{"features":{},"mounts":["type=bind,source=/synthetic/changed,target=/data,readonly"]}`)
			case "legacy", "legacy replacement", "legacy replacement false":
				delete(scenario.Before[0].Config.Labels, "devcontainer.config_file")

				if name == "legacy replacement false" {
					command.Args = append(command.Args, "--remove-existing-container", "false")
				}

				if name == "legacy replacement" {
					command.Args = append(command.Args, "--remove-existing-container")
					scenario.Before[0].ID = "removed-container"
					scenario.After = []engineContainer{nativeState("controlled-container", command.Dir, config, "running")}
					want = "fresh"
				}
			case "explicit labels", "explicit ignores inferred identity", "conflicting explicit labels":
				command.Args = append(command.Args, "--id-label", "custom=selected")
				container.Config.Labels = map[string]string{"custom": "selected", "devcontainer.local_folder": "/unrelated", "devcontainer.config_file": "/unrelated/config"}
				scenario.Before, scenario.After = []engineContainer{container}, []engineContainer{container}

				if name == "explicit ignores inferred identity" {
					container.Config.Labels["devcorator.source-config"] = "/unrelated/config"
				}

				if name == "conflicting explicit labels" {
					command.Args = append(command.Args, "--id-label=custom=other")
					want = "unknown"
				}
			case "fresh":
				scenario.Before = nil
				want = "fresh"
			case "unrelated workspace", "different config":
				unrelated := nativeState("unrelated", "/elsewhere", config, "running")

				if name == "different config" {
					unrelated = nativeState("unrelated", command.Dir, "/different/config", "running")
				}

				scenario.Before = []engineContainer{unrelated}
				want = "fresh"
			case "duplicate returned second", "duplicate returned fresh":
				duplicate := nativeState("first-native-match", command.Dir, config, "running")
				scenario.Before = []engineContainer{duplicate, container}
				scenario.After = []engineContainer{duplicate, container}

				if name == "duplicate returned fresh" {
					scenario.Before = []engineContainer{duplicate}
					want = "fresh"
				}
			case "replacement":
				command.Args = append(command.Args, "--remove-existing-container=true")
				scenario.Before[0].ID = "removed-container"
				want = "fresh"
			case "missing post state":
				scenario.After = nil
				want = "unknown"
			case "drifting labels":
				scenario.Before = []engineContainer{nativeState("controlled-container", "/elsewhere", config, "running")}
				want = "unknown"
			case "incomplete before":
				scenario.FailBefore = true
				want = "unknown"
			case "unavailable after":
				scenario.FailAfter = true
				want = "unknown"
			case "unknown returned identity":
				output = "{\"outcome\":\"success\"}\n"
				want = "unknown"
			case "malformed native output":
				output = "native bytes, not JSON\n"
				want = "unknown"
			case "error native output":
				output = "{\"outcome\":\"error\",\"containerId\":\"controlled-container\"}\n"
				want = "unknown"
			case "native failure":
				exitCode = 37
				want = "none"
			case "known identity conflict":
				container.Config.Labels["devcorator.source-config"] = "/contradictory/source"
				exitCode = 1
				want = "conflict"
			case "known binding conflict":
				container.Config.Labels["devcorator.auth-secret"] = "other-binding"
				exitCode = 1
				want = "conflict"
			case "exact before legacy":
				old := nativeState("legacy-container", command.Dir, "", "running")
				delete(old.Config.Labels, "devcontainer.config_file")
				scenario.Before = []engineContainer{old, container}
			case "legacy behind other config":
				old := nativeState("legacy-container", command.Dir, "", "running")
				delete(old.Config.Labels, "devcontainer.config_file")
				scenario.Before = []engineContainer{nativeState("other-config", command.Dir, "/other/config", "running"), old}
				want = "fresh"
			case "removing candidate":
				scenario.Before = []engineContainer{nativeState("removing-container", command.Dir, config, "removing")}
				want = "fresh"
			case "profile override identity":
				override := projectFile(t, command.Dir, "override.json", `{"image":"overridden","features":{}}`)
				command.Args = append(command.Args, "--config", config, "--override-config", override)
			case "synthetic profile":
				command.Args = append(command.Args[:2], command.Args[4:]...)
				command.Args = append(command.Args, "--additional-features", `{"example.test/features/synthetic:1":{}}`)
				scenario.Before = nil
				want = "fresh"
			}

			protected := map[string][]byte{}

			for _, relative := range []string{".devcontainer.json", "profile/devcontainer.json", ".devcontainer-lock.json", "unrelated-sentinel"} {
				data, err := os.ReadFile(filepath.Join(command.Dir, relative))

				if err != nil {
					t.Fatal(err)
				}

				protected[relative] = data
			}

			data, _ := json.Marshal(scenario)

			if err := os.WriteFile(state, data, 0600); err != nil {
				t.Fatal(err)
			}

			command.Env = append(command.Env, "ENDPOINT_STDOUT="+output, fmt.Sprintf("ENDPOINT_EXIT=%d", exitCode))
			var stdout, stderr bytes.Buffer
			command.Stdout, command.Stderr = &stdout, &stderr
			err := command.Run()
			code := 0

			for relative, original := range protected {
				data, err := os.ReadFile(filepath.Join(command.Dir, relative))

				if err != nil || !bytes.Equal(data, original) {
					t.Fatalf("source/lock/sentinel changed: %s %v", relative, err)
				}
			}

			if err != nil {
				failure, ok := err.(*exec.ExitError)

				if !ok {
					t.Fatal(err)
				}

				code = failure.ExitCode()
			}

			if code != exitCode {
				t.Fatalf("status %d want %d: %s", code, exitCode, &stderr)
			}

			if want == "conflict" {
				diagnostic := "conflicting source-config identity"

				if name == "known binding conflict" {
					diagnostic = "different auth-secret binding"
				}

				if stdout.Len() != 0 || !strings.Contains(stderr.String(), diagnostic) {
					t.Fatalf("known conflict lost: stdout=%q stderr=%q", &stdout, &stderr)
				}

				if _, err := os.Stat(observation); !os.IsNotExist(err) {
					t.Fatal("conflict delegated mutation")
				}

				return
			}

			if stdout.String() != output || !strings.Contains(stderr.String(), "native diagnostics") || strings.Contains(stderr.String(), "private name") {
				t.Fatalf("streams/private data changed: stdout=%q stderr=%q", &stdout, &stderr)
			}

			if strings.Contains(stderr.String(), "using existing container") != (want == "reused") || strings.Contains(stderr.String(), "could not establish") != (want == "unknown") {
				t.Fatalf("outcome %s: %s", want, &stderr)
			}

			if name == "changed mounts" && !strings.Contains(stderr.String(), "runtime mounts are not updated") {
				t.Fatalf("mount change implied retrofit on reuse: %s", &stderr)
			}

			observed := observe(t, observation)
			args := strings.Join(observed.Args, "|")

			if strings.Contains(name, "explicit") {
				if strings.Contains(args, "--id-label|devcontainer.local_folder=") || !strings.Contains(args, "--id-label|custom=selected") {
					t.Fatalf("explicit labels did not replace inferred labels: %q", observed.Args)
				}
			} else if name == "legacy" || name == "legacy replacement false" {
				if strings.Contains(args, "devcontainer.config_file=") || !strings.Contains(args, "devcontainer.local_folder="+command.Dir) {
					t.Fatalf("legacy matching lost: %q", observed.Args)
				}
			} else if !strings.Contains(args, "devcontainer.config_file="+config) {
				t.Fatalf("source config identity lost: %q", observed.Args)
			}

			if name == "replacement" && !strings.Contains(args, "--remove-existing-container=true") {
				t.Fatalf("explicit replacement lost: %q", observed.Args)
			}

			log, _ := os.ReadFile(state + ".log")

			if strings.Contains(string(log), "rm|") != (name == "legacy replacement") {
				t.Fatalf("unexpected replacement effect: %s", log)
			}

			if strings.Contains(args, "devcorator.overlay_profile_folder=") || strings.Contains(args, "devcorator.source-config=") {
				t.Fatalf("wrapper context added identity axes: %q", observed.Args)
			}

			if name == "fresh" && !reflect.DeepEqual(observed.Config["features"], map[string]any{"example.test/features/selected:1": map[string]any{}}) {
				t.Fatalf("fresh definition lost selected Features: %v", observed.Config)
			}
		})
	}
}

func nativeState(id, workspace, config, status string) engineContainer {
	container := engineContainer{ID: id, Created: "2020-01-01T00:00:00Z"}
	container.Config.Labels = map[string]string{"devcontainer.local_folder": workspace, "devcontainer.config_file": config}
	container.State.Status = status
	return container
}

func TestNativeUpReportsCorrelatedReuseWithoutChangingIdentity(t *testing.T) {
	binary := forwardingBinary(t)
	command, observation := controlledCommand(t, binary, "up", "--overlay", "./profile")
	projectFile(t, command.Dir, ".devcontainer.json", `{"image":"synthetic","workspaceFolder":"/different/path"}`)
	projectFile(t, command.Dir, "profile/devcontainer.json", `{"features":{}}`)
	bin := strings.TrimPrefix(command.Env[0], "PATH=")
	endpoint, _ := os.Executable()
	engine := filepath.Join(bin, "engine")

	if err := os.Symlink(endpoint, engine); err != nil {
		t.Fatal(err)
	}

	config := filepath.Join(command.Dir, ".devcontainer.json")
	before := nativeState("controlled-container", command.Dir, config, "exited")
	after := before
	after.State.Status = "running"
	state, phase, log := filepath.Join(t.TempDir(), "state"), filepath.Join(t.TempDir(), "phase"), filepath.Join(t.TempDir(), "log")
	data, _ := json.Marshal(engineScenario{Before: []engineContainer{before}, After: []engineContainer{after}})

	if err := os.WriteFile(state, data, 0600); err != nil {
		t.Fatal(err)
	}

	command.Args = append(command.Args, "--docker-path", engine)
	command.Env = append(command.Env, "ENGINE_SCENARIO="+state, "ENGINE_PHASE="+phase, "ENGINE_LOG="+log, "TMPDIR="+t.TempDir())
	var stdout, stderr bytes.Buffer
	command.Stdout, command.Stderr = &stdout, &stderr
	err := command.Run()

	if err != nil || stdout.String() != "{\"outcome\":\"success\",\"containerId\":\"controlled-container\"}\n" {
		t.Fatalf("native output/status changed: %v stdout=%q stderr=%q", err, &stdout, &stderr)
	}

	if !strings.Contains(stderr.String(), "existing container controlled-container") || !strings.Contains(stderr.String(), "not installed anew") || !strings.Contains(stderr.String(), "may differ") {
		t.Fatalf("missing truthful reuse warning: %s", &stderr)
	}

	observed := observe(t, observation)
	args := strings.Join(observed.Args, "|")

	if !strings.Contains(args, "--id-label|devcontainer.local_folder="+command.Dir) || !strings.Contains(args, "--id-label|devcontainer.config_file="+config) || strings.Contains(args, "devcorator.overlay_profile_folder=") {
		t.Fatalf("profile or temporary config became identity: %q", observed.Args)
	}
}

func TestCommandsWithoutInstanceSelectionDoNotProbeOrWarnAboutReuse(t *testing.T) {
	binary := forwardingBinary(t)

	for _, operation := range []string{"build", "read-configuration", "set-up", "run-user-commands", "features", "templates", "outdated", "upgrade", "--version", "--help", "registry"} {
		t.Run(operation, func(t *testing.T) {
			options := []string{}

			if operation == "build" || operation == "read-configuration" {
				options = []string{"--overlay", "./profile"}
			}

			command, _, state := controlledUp(t, binary, options...)
			command.Args[1] = operation

			if operation == "registry" {
				command.Args = []string{binary, "registry", "--help"}
			}

			if operation == "--help" {
				command.Args = []string{binary, "--help"}
			}

			data, _ := json.Marshal(engineScenario{Fail: true})

			if err := os.WriteFile(state, data, 0600); err != nil {
				t.Fatal(err)
			}

			var stdout, stderr bytes.Buffer
			command.Stdout, command.Stderr = &stdout, &stderr

			if err := command.Run(); err != nil {
				t.Fatalf("%s: %v %s", operation, err, &stderr)
			}

			if _, err := os.Stat(state + ".log"); !os.IsNotExist(err) {
				t.Fatalf("%s acquired unrelated engine dependency: %v", operation, err)
			}

			if strings.Contains(stderr.String(), "existing container") || strings.Contains(stderr.String(), "could not establish") || strings.Contains(stderr.String(), "Select project") {
				t.Fatalf("unsolicited selection/advisory for %s: %s", operation, &stderr)
			}
		})
	}
}

func TestOrdinaryUpPreservesNativeArgumentsAndReportsOnlyCorrelatedReuse(t *testing.T) {
	binary := forwardingBinary(t)

	for _, name := range []string{"reused", "fresh", "uncertain", "explicit", "override source identity"} {
		t.Run(name, func(t *testing.T) {
			command, observation, state := controlledUp(t, binary)
			config := filepath.Join(command.Dir, ".devcontainer.json")
			container := nativeState("controlled-container", command.Dir, config, "running")
			scenario := engineScenario{Before: []engineContainer{container}, After: []engineContainer{container}}

			switch name {
			case "fresh":
				scenario.Before = nil
			case "uncertain":
				scenario.Fail = true
			case "explicit":
				command.Args = append(command.Args, "--id-label=owner=synthetic")
				container.Config.Labels = map[string]string{"owner": "synthetic"}
				scenario.Before, scenario.After = []engineContainer{container}, []engineContainer{container}
			case "override source identity":
				override := projectFile(t, command.Dir, "override.json", `{"image":"other image"}`)
				command.Args = append(command.Args, "--config", config, "--override-config", override)
			}

			data, _ := json.Marshal(scenario)

			if err := os.WriteFile(state, data, 0600); err != nil {
				t.Fatal(err)
			}

			var stdout, stderr bytes.Buffer
			command.Stdout, command.Stderr = &stdout, &stderr

			if err := command.Run(); err != nil {
				t.Fatalf("ordinary up: %v %s", err, &stderr)
			}

			want := append([]string{"up", "--docker-compose-path", "podman-compose"}, command.Args[2:]...)

			if observed := observe(t, observation); !reflect.DeepEqual(observed.Args, want) {
				t.Fatalf("ordinary native argv changed: %q want %q", observed.Args, want)
			}

			if stdout.String() != "{\"outcome\":\"success\",\"containerId\":\"controlled-container\"}\n" || strings.Contains(stderr.String(), "using existing container") != (name != "fresh" && name != "uncertain") || strings.Contains(stderr.String(), "could not establish") != (name == "uncertain") {
				t.Fatalf("ordinary %s stdout=%q stderr=%q", name, &stdout, &stderr)
			}
		})
	}
}

func TestExecPreservesTerminalAndInputStreams(t *testing.T) {
	binary := forwardingBinary(t)
	command, observation := controlledCommand(t, binary, "exec", "--container-id", "selected", "child", "--profile", "opaque")
	installLifecycleRuntime(t, command, []runtimeSubject{subject("selected", command.Dir, command.Dir+"/config.json", "running")})
	master, err := pty.Start(command)

	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = master.Close(); _ = command.Process.Kill() })
	_, _ = io.ReadAll(master)

	if err := command.Wait(); err != nil {
		t.Fatal(err)
	}

	if observed := observe(t, observation); !reflect.DeepEqual(observed.Terminal, []bool{true, true, true}) {
		t.Fatalf("exec lost terminal streams: %+v", observed)
	}

	command, observation = controlledCommand(t, binary, "exec", "--", "child", "--profile", "opaque")
	installLifecycleRuntime(t, command, []runtimeSubject{subject("selected", command.Dir, command.Dir+"/config.json", "running")})
	command.Env = append(command.Env, "ENDPOINT_READ_INPUT=1")
	command.Stdin = strings.NewReader("child input\n")
	var stdout, stderr bytes.Buffer
	command.Stdout, command.Stderr = &stdout, &stderr

	if err := command.Run(); err != nil {
		t.Fatal(err)
	}

	if observed := observe(t, observation); observed.Input != "child input\n" || stdout.String() != "{\"outcome\":\"success\",\"containerId\":\"controlled-container\"}\n" || stderr.String() != "native diagnostics\n" {
		t.Fatalf("exec changed child streams: %+v stdout=%q stderr=%q", observed, &stdout, &stderr)
	}
}
