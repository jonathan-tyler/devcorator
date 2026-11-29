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
	"time"

	"github.com/chzyer/readline"
	"github.com/creack/pty"
)

type runtimeBindMount struct {
	Type, Source, Destination string
}

type runtimeSubject struct {
	ID, Name string
	State    struct{ Status string }
	Config   struct{ Labels map[string]string }

	Mounts []runtimeBindMount `json:",omitempty"`
}

func subject(id, workspace, config, state string) runtimeSubject {
	result := runtimeSubject{ID: id, Name: "/same name"}
	result.State.Status = state
	result.Config.Labels = map[string]string{"devcontainer.local_folder": workspace}

	if config != "" {
		result.Config.Labels["devcontainer.config_file"] = config
	}

	return result
}

// The actual runtime adapter invokes this process. Its persisted state is synthetic;
// no container engine is called and no claim of real volume preservation is made.
func lifecycleRuntimeEndpoint() {
	data, err := os.ReadFile(os.Getenv("LIFECYCLE_STATE"))

	if err != nil {
		panic(err)
	}

	var subjects []runtimeSubject

	if err := json.Unmarshal(data, &subjects); err != nil {
		panic(err)
	}

	log, err := os.OpenFile(os.Getenv("LIFECYCLE_LOG"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)

	if err != nil {
		panic(err)
	}

	_ = json.NewEncoder(log).Encode(os.Args[1:])
	_ = log.Close()
	args := os.Args[1:]

	if args[0] == "ps" {
		for _, item := range subjects {
			fmt.Println(item.ID)
		}

		os.Exit(0)
	}

	id := args[len(args)-1]

	for index, item := range subjects {
		if item.ID != id {
			continue
		}

		switch args[0] {
		case "inspect":
			if os.Getenv("LIFECYCLE_STALE") != "" {
				marker := os.Getenv("LIFECYCLE_STATE") + ".inspected-" + id

				if _, err := os.Stat(marker); err == nil {
					if os.Getenv("LIFECYCLE_STALE") == "missing" {
						os.Exit(1)
					}

					item.Config.Labels["devcontainer.local_folder"] = "/changed"
				}

				_ = os.WriteFile(marker, nil, 0600)
			}

			_ = json.NewEncoder(os.Stdout).Encode([]runtimeSubject{item})
			os.Exit(0)
		case "stop":
			subjects[index].State.Status = "exited"
		case "rm":
			if item.State.Status == "running" {
				os.Exit(3)
			}

			subjects = append(subjects[:index], subjects[index+1:]...)
		default:
			os.Exit(4)
		}

		data, _ := json.Marshal(subjects)
		_ = os.WriteFile(os.Getenv("LIFECYCLE_STATE"), data, 0600)
		os.Exit(0)
	}

	os.Exit(1)
}

func installLifecycleRuntime(t *testing.T, command *exec.Cmd, subjects []runtimeSubject) (string, string) {
	t.Helper()
	bin := strings.TrimPrefix(command.Env[0], "PATH=")
	endpoint, err := os.Executable()

	if err != nil {
		t.Fatal(err)
	}

	if err := os.Symlink(endpoint, filepath.Join(bin, "podman")); err != nil {
		t.Fatal(err)
	}

	state := filepath.Join(t.TempDir(), "state.json")
	log := filepath.Join(t.TempDir(), "runtime.jsonl")
	writeSubjects(t, state, subjects)
	command.Env = append(command.Env, "LIFECYCLE_STATE="+state, "LIFECYCLE_LOG="+log)
	return state, log
}

func writeSubjects(t *testing.T, path string, subjects []runtimeSubject) {
	t.Helper()
	data, err := json.Marshal(subjects)

	if err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
}

func runtimeEffects(t *testing.T, log string) [][]string {
	t.Helper()
	data, err := os.ReadFile(log)

	if os.IsNotExist(err) {
		return [][]string{}
	}

	if err != nil {
		t.Fatal(err)
	}

	effects := [][]string{}
	decoder := json.NewDecoder(bytes.NewReader(data))

	for decoder.More() {
		var args []string

		if err := decoder.Decode(&args); err != nil {
			t.Fatal(err)
		}

		if args[0] != "ps" && args[0] != "inspect" {
			effects = append(effects, args)
		}
	}

	return effects
}

func TestWorkspaceContainerList(t *testing.T) {
	binary := forwardingBinary(t)

	for _, all := range []bool{false, true} {
		t.Run(fmt.Sprint(all), func(t *testing.T) {
			command, native := controlledCommand(t, binary, "list", "--json")

			if all {
				command.Args = append(command.Args, "--all")
			}

			workspace := command.Dir
			wrapped := subject("a-wrapped", workspace, "/temporary/effective.json", "running")
			wrapped.Config.Labels["devcorator.source-config"] = workspace + "/original.json"
			wrapped.Config.Labels["devcorator.effective-config"] = "/temporary/effective.json"
			unknown := subject("c-unknown", workspace, "/temporary/without-source.json", "running")
			unknown.Config.Labels["devcorator.overlay_profile_folder"] = workspace + "/overlay"
			subjects := []runtimeSubject{
				wrapped,
				subject("b-native", workspace, workspace+"/.devcontainer/devcontainer.json", "running"),
				unknown,
				subject("d-stopped", workspace, workspace+"/stopped.json", "exited"),
				subject("other", workspace+"-other", workspace+"/shared.json", "running"),
				subject("nested", workspace+"/nested", workspace+"/shared.json", "running"),
				subject("ancestor", filepath.Dir(workspace), workspace+"/shared.json", "running"),
				subject("no-workspace", "", workspace+"/shared.json", "running"),
			}

			_, log := installLifecycleRuntime(t, command, subjects)
			var stdout, stderr bytes.Buffer
			command.Stdout, command.Stderr = &stdout, &stderr

			if err := command.Run(); err != nil {
				t.Fatalf("list: %v %s", err, &stderr)
			}

			expected := fmt.Sprintf(`[{"id":"a-wrapped","name":"same name","state":"running","workspaceFolder":%q,"configFile":%q},{"id":"b-native","name":"same name","state":"running","workspaceFolder":%q,"configFile":%q},{"id":"c-unknown","name":"same name","state":"running","workspaceFolder":%q,"configFile":null}`, workspace, workspace+"/original.json", workspace, workspace+"/.devcontainer/devcontainer.json", workspace)

			if all {
				expected += fmt.Sprintf(`,{"id":"d-stopped","name":"same name","state":"exited","workspaceFolder":%q,"configFile":%q}`, workspace, workspace+"/stopped.json")
			}

			expected += "]\n"

			if stdout.String() != expected || stderr.Len() != 0 || len(runtimeEffects(t, log)) != 0 {
				t.Fatalf("wrong list: stdout=%s stderr=%s", &stdout, &stderr)
			}

			if _, err := os.Stat(native); !os.IsNotExist(err) {
				t.Fatal("list invoked native CLI")
			}
		})
	}
}

func TestListExplicitWorkspaceEmptyAndTable(t *testing.T) {
	binary := forwardingBinary(t)

	for _, mode := range []string{"empty", "explicit", "table"} {
		t.Run(mode, func(t *testing.T) {
			command, _ := controlledCommand(t, binary, "list")
			workspace := command.Dir + "/chosen"
			args := []string{"--workspace-folder", workspace}

			if mode != "table" {
				args = append(args, "--json")
			}

			command.Args = append(command.Args, args...)
			subjects := []runtimeSubject{subject("chosen", workspace, "", "running")}

			if mode == "empty" {
				subjects = nil
			}

			installLifecycleRuntime(t, command, subjects)
			output, err := command.CombinedOutput()

			if err != nil {
				t.Fatalf("list: %v %s", err, output)
			}

			if mode == "empty" && string(output) != "[]\n" {
				t.Fatalf("empty set: %s", output)
			}

			if mode == "table" {
				for _, field := range []string{"ID", "NAME", "STATE", "WORKSPACE", "CONFIG", "chosen", "same name", "running", workspace, "unknown"} {
					if !strings.Contains(string(output), field) {
						t.Fatalf("table lacks %q: %s", field, output)
					}
				}
			} else if mode == "explicit" && !strings.Contains(string(output), `"id":"chosen"`) {
				t.Fatalf("explicit workspace failed: %s", output)
			}
		})
	}
}

func TestLifecycleActionsAndSelectorIntersection(t *testing.T) {
	binary := forwardingBinary(t)

	for _, scenario := range []struct {
		name, action, state, config, workspace, stale string
		args                                          []string
		effects                                       [][]string
		fails                                         bool
	}{
		{name: "stop retains", action: "stop", state: "running", effects: [][]string{{"stop", "selected"}}},
		{name: "down running", action: "down", state: "running", effects: [][]string{{"stop", "selected"}, {"rm", "selected"}}},
		{name: "down stopped", action: "down", state: "exited", effects: [][]string{{"rm", "selected"}}},
		{name: "explicit stopped no-op", action: "stop", state: "exited", args: []string{"--container-id", "selected"}},
		{name: "automatic stop ignores stopped", action: "stop", state: "exited", fails: true},
		{name: "unknown config excluded", action: "down", state: "running", config: "absent", fails: true},
		{name: "unknown config explicit", action: "down", state: "running", config: "absent", args: []string{"--container-id", "selected"}, effects: [][]string{{"stop", "selected"}, {"rm", "selected"}}},
		{name: "unknown config cannot match", action: "down", state: "running", config: "absent", args: []string{"--container-id", "selected", "--config", "/requested.json"}, fails: true},
		{name: "explicit workspace contradicts", action: "down", state: "running", args: []string{"--container-id", "selected", "--workspace-folder", "/different"}, fails: true},
		{name: "explicit config contradicts", action: "stop", state: "running", args: []string{"--container-id", "selected", "--config", "/different.json"}, fails: true},
		{name: "workspace unverifiable", action: "down", state: "running", workspace: "absent", args: []string{"--container-id", "selected"}, fails: true},
		{name: "missing ID", action: "stop", state: "running", args: []string{"--container-id", "missing"}, fails: true},
		{name: "changed ID observation", action: "down", state: "running", stale: "changed", fails: true},
		{name: "disappeared ID", action: "stop", state: "running", stale: "missing", fails: true},
		{name: "exec stopped", action: "exec", state: "exited", args: []string{"--container-id", "selected", "printf"}, fails: true},
		{name: "exec contradictory", action: "exec", state: "running", args: []string{"--container-id", "selected", "--workspace-folder", "/different", "printf"}, fails: true},
		{name: "exec missing", action: "exec", state: "running", args: []string{"--container-id", "missing", "printf"}, fails: true},
		{name: "exec changed after discovery", action: "exec", state: "running", stale: "changed", args: []string{"printf"}, fails: true},
		{name: "exec disappeared after discovery", action: "exec", state: "running", stale: "missing", args: []string{"--container-id", "selected", "printf"}, fails: true},
		{name: "exec unknown config excluded", action: "exec", state: "running", config: "absent", args: []string{"printf"}, fails: true},
		{name: "exec unknown config cannot match", action: "exec", state: "running", config: "absent", args: []string{"--container-id", "selected", "--config", "/requested.json", "printf"}, fails: true},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			command, native := controlledCommand(t, binary, append([]string{scenario.action}, scenario.args...)...)
			workspace, config := command.Dir, command.Dir+"/original.json"

			if scenario.config == "absent" {
				config = ""
			}

			if scenario.workspace == "absent" {
				workspace = ""
			}

			subjects := []runtimeSubject{subject("selected", workspace, config, scenario.state), subject("unrelated", "/unrelated", "/other.json", "running")}
			state, log := installLifecycleRuntime(t, command, subjects)

			if scenario.stale != "" {
				command.Env = append(command.Env, "LIFECYCLE_STALE="+scenario.stale)
			}

			output, err := command.CombinedOutput()

			if (err != nil) != scenario.fails {
				t.Fatalf("unexpected result: %v %s", err, output)
			}

			effects := runtimeEffects(t, log)

			if !reflect.DeepEqual(effects, append([][]string{}, scenario.effects...)) {
				t.Fatalf("unsafe effects: %q want %q", effects, scenario.effects)
			}

			data, _ := os.ReadFile(state)
			var final []runtimeSubject
			_ = json.Unmarshal(data, &final)
			expected := subjects

			if len(scenario.effects) > 0 {
				if scenario.action == "down" {
					expected = subjects[1:]
				} else {
					expected[0].State.Status = "exited"
				}
			}

			if !reflect.DeepEqual(final, expected) {
				t.Fatalf("wrong final state: %+v want %+v", final, expected)
			}

			if scenario.name == "explicit stopped no-op" && !strings.Contains(string(output), "already stopped; unchanged") {
				t.Fatalf("unclear no-op: %s", output)
			}

			if _, err := os.Stat(native); !os.IsNotExist(err) {
				t.Fatal("direct operation invoked native CLI")
			}
		})
	}
}

func TestDuplicateInstancesPickerAndScriptDisambiguation(t *testing.T) {
	binary := forwardingBinary(t)

	for _, action := range []string{"stop", "down", "exec"} {
		for _, mode := range []string{"script rejection", "terminal rejection", "nonterminal opt-in", "explicit", "explicit terminal", "single", "single opt-in", "picker", "cancel", "stale picker"} {
			t.Run(action+"/"+mode, func(t *testing.T) {
				args := []string{action}

				if mode == "explicit" || mode == "explicit terminal" {
					args = append(args, "--container-id", "second")
				}

				if mode == "picker" || mode == "cancel" || mode == "stale picker" || mode == "nonterminal opt-in" || mode == "single opt-in" || mode == "explicit terminal" {
					args = append(args, "--pick")
				}

				if action == "exec" {
					args = append(args, "printf", "--pick", "--config", "child flag")
				}

				command, native := controlledCommand(t, binary, args...)
				workspace := command.Dir
				subjects := []runtimeSubject{subject("first", workspace, workspace+"/config.json", "running"), subject("second", workspace, workspace+"/config.json", "running")}

				if mode == "single" || mode == "single opt-in" {
					subjects = subjects[1:]
				}

				_, log := installLifecycleRuntime(t, command, subjects)
				var stdout, stderr bytes.Buffer
				command.Stdout, command.Stderr = &stdout, &stderr

				if mode == "stale picker" {
					command.Env = append(command.Env, "LIFECYCLE_STALE=changed")
				}

				var err error
				transcript := ""

				if mode == "picker" || mode == "cancel" || mode == "stale picker" || mode == "terminal rejection" || mode == "single opt-in" || mode == "explicit terminal" {
					keys := "\x1b[B\r"

					if mode == "cancel" {
						keys = "\x03"
					}

					transcript, err = terminalSelectionFor(t, command, keys, "Select workspace container")
				} else {
					err = command.Run()
				}

				success := mode == "explicit" || mode == "explicit terminal" || mode == "picker" || mode == "single" || mode == "single opt-in"

				if (err == nil) != success {
					t.Fatalf("selection: %v stdout=%s stderr=%s terminal=%s", err, &stdout, &stderr, transcript)
				}

				if mode == "picker" && (!strings.Contains(transcript, "first") || !strings.Contains(transcript, "second") || !strings.Contains(transcript, workspace) || !strings.Contains(transcript, "config.json") || !strings.Contains(transcript, "running")) {
					t.Fatalf("instance identity missing from picker: %s", transcript)
				}

				if mode == "script rejection" || mode == "terminal rejection" {
					diagnostic := stderr.String() + transcript

					if !strings.Contains(diagnostic, "multiple eligible containers") || !strings.Contains(diagnostic, "--pick") || !strings.Contains(diagnostic, "--container-id") || strings.Contains(diagnostic, "Select workspace container") || stdout.Len() != 0 {
						t.Fatalf("ambiguity opened UI or unclear rejection: %q stdout=%q", diagnostic, &stdout)
					}
				}

				if mode == "nonterminal opt-in" && (!strings.Contains(stderr.String(), "--pick requires stdin and stderr terminals") || stdout.Len() != 0) {
					t.Fatalf("nonterminal opt-in: stdout=%q stderr=%q", &stdout, &stderr)
				}

				if (mode == "single opt-in" || mode == "explicit terminal") && strings.Contains(transcript, "Select workspace container") {
					t.Fatalf("resolved selection opened UI: %s", transcript)
				}

				if mode == "cancel" && (!strings.Contains(transcript, "Select workspace container") || !strings.Contains(transcript, "selection cancelled")) {
					t.Fatalf("cancellation did not reach picker: %s", transcript)
				}

				expected := [][]string{}

				if success && action != "exec" {
					expected = append(expected, []string{"stop", "second"})

					if action == "down" {
						expected = append(expected, []string{"rm", "second"})
					}
				}

				if effects := runtimeEffects(t, log); !reflect.DeepEqual(effects, expected) {
					t.Fatalf("wrong instance/effects: %q want %q", effects, expected)
				}

				if success && action == "exec" {
					if observed := observe(t, native); !reflect.DeepEqual(observed.Args, []string{"exec", "--docker-path", "podman", "--docker-compose-path", "podman-compose", "--container-id", "second", "printf", "--pick", "--config", "child flag"}) {
						t.Fatalf("wrong exec instance or argv: %q", observed.Args)
					}
				} else if _, err := os.Stat(native); !os.IsNotExist(err) {
					t.Fatal("rejected/non-exec selection delegated native work")
				}

				home := strings.TrimPrefix(command.Env[1], "HOME=")
				entries, err := os.ReadDir(home)

				if err != nil || len(entries) != 0 {
					t.Fatalf("persisted selection: %v %v", entries, err)
				}
			})
		}
	}
}

func nativeTerminalObservation() {
	if os.Getenv("ENDPOINT_TTY") != "1" {
		return
	}

	fmt.Fprintf(os.Stdout, "tty:%t/%t/%t\n", readline.IsTerminal(int(os.Stdin.Fd())), readline.IsTerminal(int(os.Stdout.Fd())), readline.IsTerminal(int(os.Stderr.Fd())))
}

func TestExecStreamsAndTerminalDescriptors(t *testing.T) {
	binary := forwardingBinary(t)
	command, _ := controlledCommand(t, binary, "exec", "cat", "--help", "")
	installLifecycleRuntime(t, command, []runtimeSubject{subject("selected", command.Dir, command.Dir+"/config.json", "running")})
	command.Env = append(command.Env, "ENDPOINT_STDIN=1", "ENDPOINT_EXIT=27")
	command.Stdin = strings.NewReader("literal stdin\n")
	var stdout, stderr bytes.Buffer
	command.Stdout, command.Stderr = &stdout, &stderr
	err := command.Run()
	exit, ok := err.(*exec.ExitError)

	if !ok || exit.ExitCode() != 27 || stdout.String() != "literal stdin\n{\"outcome\":\"success\",\"containerId\":\"controlled-container\"}\n" || stderr.String() != "native diagnostics\n" {
		t.Fatalf("streams/status: %v stdout=%q stderr=%q", err, &stdout, &stderr)
	}

	terminal, _ := controlledCommand(t, binary, "exec", "printf", "hello")
	installLifecycleRuntime(t, terminal, []runtimeSubject{subject("selected", terminal.Dir, terminal.Dir+"/config.json", "running")})
	terminal.Env = append(terminal.Env, "ENDPOINT_TTY=1", "TERM=xterm")
	master, err := pty.Start(terminal)

	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = master.Close(); _ = terminal.Process.Kill() })
	done := make(chan string, 1)

	go func() {
		output, _ := io.ReadAll(master)
		done <- string(output)
	}()

	select {
	case output := <-done:
		if err := terminal.Wait(); err != nil || !strings.Contains(output, "tty:true/true/true") {
			t.Fatalf("terminal descriptors: %v %q", err, output)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("terminal exec did not terminate")
	}
}

func TestConfigAcrossWorkspacesAndInvalidIdentity(t *testing.T) {
	binary := forwardingBinary(t)

	for _, mode := range []string{"ambiguous", "workspace intersection", "ID intersection", "contradictory metadata", "effective only", "malformed config"} {
		t.Run(mode, func(t *testing.T) {
			command, native := controlledCommand(t, binary, "exec", "--config", "/shared.json")
			first := subject("first", command.Dir, "/shared.json", "running")
			second := subject("second", "/other-workspace", "/shared.json", "running")

			switch mode {
			case "workspace intersection":
				command.Args = append(command.Args, "--workspace-folder", "/other-workspace")
			case "ID intersection":
				command.Args = append(command.Args, "--container-id", "second")
			case "contradictory metadata":
				second.Config.Labels["devcorator.source-config"] = "/different.json"
				command.Args = append(command.Args, "--container-id", "second")
			case "effective only":
				second.Config.Labels["devcorator.effective-config"] = "/shared.json"
				command.Args = append(command.Args, "--container-id", "second")
			case "malformed config":
				second.Config.Labels["devcontainer.config_file"] = "relative.json"
				command.Args = append(command.Args, "--container-id", "second")
			}

			command.Args = append(command.Args, "printf", "hello")
			_, log := installLifecycleRuntime(t, command, []runtimeSubject{first, second})
			output, err := command.CombinedOutput()
			success := mode == "workspace intersection" || mode == "ID intersection"

			if (err == nil) != success || len(runtimeEffects(t, log)) != 0 {
				t.Fatalf("config/workspace identity: %v %s", err, output)
			}

			if success {
				observed := observe(t, native)

				if !strings.Contains(strings.Join(observed.Args, "|"), "--container-id|second|printf") {
					t.Fatalf("wrong exact ID: %q", observed.Args)
				}
			} else if _, err := os.Stat(native); !os.IsNotExist(err) {
				t.Fatal("rejection executed native command")
			}
		})
	}
}

func TestLifecycleProviderSettingsAndSourcePreservation(t *testing.T) {
	binary := forwardingBinary(t)

	for _, override := range []bool{false, true} {
		t.Run(fmt.Sprint(override), func(t *testing.T) {
			command, native := controlledCommand(t, binary, "exec")
			installLifecycleRuntime(t, command, []runtimeSubject{subject("selected", command.Dir, command.Dir+"/source.json", "running")})
			home := strings.TrimPrefix(command.Env[1], "HOME=")
			bin := strings.TrimPrefix(command.Env[0], "PATH=")
			settingsDir := filepath.Join(home, "devcorator")

			if err := os.MkdirAll(settingsDir, 0700); err != nil {
				t.Fatal(err)
			}

			engine, compose := filepath.Join(bin, "podman"), "/configured/compose"
			settings := fmt.Sprintf(`{"dockerPath":%q,"dockerComposePath":%q,"overlayProfilesDirectory":"/missing/profiles","authSecret":"unused-secret"}`, engine, compose)
			path := filepath.Join(settingsDir, "config.jsonc")

			if err := os.WriteFile(path, []byte(settings), 0600); err != nil {
				t.Fatal(err)
			}

			if override {
				endpoint, _ := os.Executable()
				engine, compose = filepath.Join(command.Dir, "chosen engine"), "/explicit/compose"

				if err := os.Symlink(endpoint, engine); err != nil {
					t.Fatal(err)
				}

				command.Args = append(command.Args, "--docker-path", "./chosen engine", "--docker-compose-path", compose)
			}

			command.Args = append(command.Args, "printf", "--profile", "opaque", "--overlay", "", "two words")
			output, err := command.CombinedOutput()

			if err != nil {
				t.Fatalf("provider selection: %v %s", err, output)
			}

			expected := []string{"exec", "--docker-path", engine, "--docker-compose-path", compose, "--container-id", "selected", "printf", "--profile", "opaque", "--overlay", "", "two words"}

			if observed := observe(t, native); !reflect.DeepEqual(observed.Args, expected) {
				t.Fatalf("provider precedence: %q want %q", observed.Args, expected)
			}

			if data, err := os.ReadFile(path); err != nil || string(data) != settings {
				t.Fatal("settings changed")
			}
		})
	}
}
