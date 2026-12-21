package main_test

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/creack/pty"
	"github.com/jonathan-tyler/devcorator/components/overlayprofiles"
	"github.com/jonathan-tyler/devcorator/tests/clitest"
	"golang.org/x/sys/unix"
)

const existingRunID = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

type runEvent struct {
	Tool string
	Args []string
}

type runDefinition struct {
	Image             string
	DockerComposeFile string
	RunArgs           []string
	Features          map[string]any
	Mounts            []string
}

func freshEndpoint() int {
	args := os.Args[1:]
	tool := filepath.Base(os.Args[0])
	mode := os.Getenv("FRESH_MODE")
	state := os.Getenv("FRESH_STATE")
	log, err := os.OpenFile(state+".events", os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	mustFreshIO(err)
	mustFreshIO(json.NewEncoder(log).Encode(runEvent{tool, args}))
	mustFreshIO(log.Close())

	if tool == "devcontainer" {
		return freshNative(args, state, mode)
	}

	var subjects []runtimeSubject
	readFreshJSON(state, &subjects)

	switch args[0] {
	case "info":
		fmt.Println("true amd64")
		return 0
	case "ps":
		filter := strings.TrimPrefix(optionValue(args, "--filter"), "label=")
		key, value, valid := strings.Cut(filter, "=")

		if !valid {
			return 67
		}

		for _, item := range subjects {
			if item.Config.Labels[key] == value {
				fmt.Println(item.ID)
			}
		}

		return 0
	case "run":
		if mode == "interrupt-allocation" {
			waitForRunSignal(state)
			return 78
		}

		name := optionValue(args, "--name")

		for _, item := range subjects {
			if name != "" && name == strings.TrimPrefix(item.Name, "/") {
				fmt.Fprintln(os.Stderr, "name already in use")
				return 71
			}
		}

		container := subject(fmt.Sprintf("%064x", len(subjects)+1), "", "", "running")
		container.Name = "/" + name
		key, value, _ := strings.Cut(optionValue(args, "-l"), "=")
		container.Config.Labels[key] = value
		writeFreshJSON(state, append(subjects, container))
		fmt.Println(container.ID)
		return 0
	}

	id := args[len(args)-1]

	for index, item := range subjects {
		if item.ID != id {
			continue
		}

		switch args[0] {
		case "inspect":
			mustFreshIO(json.NewEncoder(os.Stdout).Encode([]runtimeSubject{item}))
		case "stop":
			if strings.Contains(mode, "stop-fails") {
				return 72
			}

			subjects[index].State.Status = "exited"
			writeFreshJSON(state, subjects)
		case "rm":
			if len(args) != 2 || item.State.Status == "running" || mode == "remove-fails" {
				return 73
			}

			writeFreshJSON(state, slices.Delete(subjects, index, index+1))
		default:
			return 74
		}

		return 0
	}

	return 75
}

func freshNative(args []string, state, mode string) int {
	if mode == "guard-native-lookup" {
		switch args[0] {
		case "--version", "read-configuration":
			native := os.Getenv("FRESH_NATIVE_CLI")
			mustFreshIO(os.Setenv("PATH", os.Getenv("FRESH_NATIVE_PATH")))
			mustFreshIO(syscall.Exec(native, append([]string{native}, args...), os.Environ()))
		}

		return 78
	}

	switch args[0] {
	case "read-configuration":
		fmt.Fprintln(os.Stdout, "native lookup output")
		fmt.Fprintln(os.Stderr, "native lookup failure")

		return 37
	case "--version":
		if mode == "untested-cli" {
			fmt.Println(os.Getenv("TEST_CLI_VERSION"))
		} else {
			fmt.Println(overlayprofiles.SupportedDevContainerCLI())
		}

		return 0
	case "up":
		if os.Getenv("FRESH_STARTUP_CLIENT") != "" {
			client := exec.Command("/bin/sleep", "30")

			mustFreshIO(client.Start())
			mustFreshIO(os.WriteFile(state+".client", []byte(fmt.Sprint(client.Process.Pid)), 0600))
			mustFreshIO(client.Process.Release())
		}

		if mode == "startup-tty" || mode == "startup-tty-failure" {
			if code := readRunTerminal(state, "hook"); code != 0 {
				return code
			}
		}

		workspace := optionValue(args, "--workspace-folder")
		config := optionValue(args, "--override-config")

		if config == "" {
			config = optionValue(args, "--config")
		}

		if config == "" {
			config = filepath.Join(workspace, ".devcontainer.json")
		}

		var definition runDefinition

		readFreshJSON(config, &definition)
		writeFreshJSON(state+".definition", definition)

		if definition.DockerComposeFile != "" {
			compose := exec.Command(optionValue(args, "--docker-compose-path"), "up")
			compose.Stdout, compose.Stderr = os.Stdout, os.Stderr

			if err := compose.Run(); err != nil {
				return 42
			}

			return 0
		}

		engineArgs := []string{"run", "-l", optionValue(args, "--id-label")}
		engineArgs = append(engineArgs, definition.RunArgs...)
		engineArgs = append(engineArgs, definition.Image)
		engine := exec.Command(optionValue(args, "--docker-path"), engineArgs...)
		engine.Stderr = os.Stderr
		output, err := engine.Output()

		if err != nil {
			return 42
		}

		id := strings.TrimSpace(string(output))

		switch mode {
		case "startup-hook-success", "startup-hook-failure", "startup-feature-hook":
			if mode == "startup-feature-hook" {
				fmt.Fprintln(os.Stderr, `{"type":"raw","level":3,"timestamp":1767323045000,"text":"\u001b[1mRunning the onCreateCommand from Feature 'synthetic'...\u001b[0m\r\n\r\n","channel":"postCreate"}`)
			} else {
				fmt.Fprint(os.Stderr, "[2026-01-02T03:04:05.000Z] Running the postCreateCommand from devcontainer.json...\r\n\r\n")
			}

			if code := readRunTerminal(state, "hook"); code != 0 {
				return code
			}

			if mode == "startup-hook-failure" {
				fmt.Fprintln(os.Stderr, "synthetic hook failed")
				return 42
			}
		case "startup-tty-after-allocation":
			return readRunTerminal(state, "hook")
		case "startup-tty-failure":
			fmt.Fprintln(os.Stderr, "synthetic hook failed")
			return 42
		case "partial":
			return 42
		case "interrupt-up":
			waitForRunSignal(state)
		case "wrong-id":
			id = existingRunID
		case "missing-id":
			id = ""
		}

		mustFreshIO(json.NewEncoder(os.Stdout).Encode(map[string]string{"outcome": "success", "containerId": id}))
		return 0
	case "exec":
		id := optionValue(args, "--container-id")
		var subjects []runtimeSubject
		readFreshJSON(state, &subjects)
		owned := slices.ContainsFunc(subjects, func(item runtimeSubject) bool {
			return item.ID == id && id != existingRunID && item.State.Status == "running"
		})

		if !owned {
			return 76
		}

		switch mode {
		case "startup-tty":
			nativeTerminalObservation()

			if code := readRunTerminal(state, "command"); code != 0 {
				return code
			}

		case "interrupt-exec", "interrupt-exec-stop-fails":
			waitForRunSignal(state)
		case "child-signal":
			_ = syscall.Kill(os.Getpid(), syscall.SIGTERM)
			select {}
		case "tty":
			nativeTerminalObservation()
		case "streams":
			_, err := io.Copy(os.Stdout, os.Stdin)
			mustFreshIO(err)
			fmt.Fprintln(os.Stderr, "child stderr")
			return 27
		case "child-fails-stop-fails":
			return 27
		default:
			fmt.Fprintln(os.Stdout, "child stdout")
		}

		return 0
	default:
		return 77
	}
}

func optionValue(args []string, name string) string {
	for index, arg := range args {
		if arg == "--" {
			break
		}

		key, value, inline := strings.Cut(arg, "=")

		if key == name {
			if inline {
				return value
			}

			return args[index+1]
		}
	}

	return ""
}

func readRunTerminal(state, phase string) int {
	group := syscall.Getpgrp()
	foreground, err := unix.IoctlGetInt(int(os.Stdin.Fd()), unix.TIOCGPGRP)

	if err != nil || group != foreground {
		fmt.Fprintf(os.Stderr, "%s is not in the terminal foreground: group=%d foreground=%d error=%v\n", phase, group, foreground, err)
		return 41
	}

	mustFreshIO(os.WriteFile(state+"."+phase+".ready", []byte(fmt.Sprint(group)), 0600))

	answer, err := bufio.NewReader(os.Stdin).ReadString('\n')

	if err != nil {
		return 43
	}

	mustFreshIO(os.WriteFile(state+"."+phase+".answer", []byte(answer), 0600))
	return 0
}

func waitForRunSignal(state string) {
	mustFreshIO(os.WriteFile(state+".ready", nil, 0600))
	time.Sleep(30 * time.Second)
}

func readFreshJSON(path string, value any) {
	data, err := os.ReadFile(path)
	mustFreshIO(err)
	mustFreshIO(json.Unmarshal(data, value))
}

func writeFreshJSON(path string, value any) {
	data, err := json.Marshal(value)
	mustFreshIO(err)
	mustFreshIO(os.WriteFile(path, data, 0600))
}

func mustFreshIO(err error) {
	if err != nil {
		panic(err)
	}
}

func freshProcess(t *testing.T, binary, mode string, args ...string) (*exec.Cmd, string) {
	t.Helper()
	command, _ := controlledCommand(t, binary, append([]string{"run"}, args...)...)
	bin := strings.TrimPrefix(command.Env[0], "PATH=")
	executable, err := os.Executable()

	if err != nil {
		t.Fatal(err)
	}

	if err := os.Symlink(executable, filepath.Join(bin, "podman")); err != nil {
		t.Fatal(err)
	}

	if err := os.Symlink(executable, filepath.Join(bin, "configured-engine")); err != nil {
		t.Fatal(err)
	}

	for _, utility := range []string{"basename", "dirname", "tr"} {
		target, err := exec.LookPath(utility)

		if err != nil {
			t.Fatal(err)
		}

		if err := os.Symlink(target, filepath.Join(bin, utility)); err != nil {
			t.Fatal(err)
		}
	}

	state := projectFile(t, command.Dir, "controlled-engine.json", "[]")
	sentinel := subject(existingRunID, command.Dir, filepath.Join(command.Dir, ".devcontainer.json"), "running")
	sentinel.Name = "/existing"
	writeSubjects(t, state, []runtimeSubject{sentinel})
	projectFile(t, command.Dir, ".devcontainer.json", `{"image":"base-image"}`)
	command.Env = append(command.Env, "FRESH_STATE="+state, "FRESH_MODE="+mode, "TMPDIR="+t.TempDir())

	return command, state
}

func freshEvents(t *testing.T, state string) []runEvent {
	t.Helper()
	raw, err := os.ReadFile(state + ".events")

	if errors.Is(err, os.ErrNotExist) {
		return nil
	}

	if err != nil {
		t.Fatal(err)
	}

	var events []runEvent
	decoder := json.NewDecoder(bytes.NewReader(raw))

	for decoder.More() {
		var event runEvent

		if err := decoder.Decode(&event); err != nil {
			t.Fatal(err)
		}

		events = append(events, event)
	}

	return events
}

func assertFreshDisposition(t *testing.T, state string, states ...string) []runtimeSubject {
	t.Helper()
	var subjects []runtimeSubject
	readFreshJSON(state, &subjects)

	if len(subjects) != 1+len(states) || subjects[0].ID != existingRunID || subjects[0].State.Status != "running" {
		t.Fatalf("unrelated ID changed or unexpected allocation: %+v", subjects)
	}

	for index, want := range states {
		if subjects[index+1].State.Status != want {
			t.Fatalf("allocation %d: %+v; want %s", index, subjects[index+1], want)
		}
	}

	for _, event := range freshEvents(t, state) {
		if (event.Args[0] == "rm" || event.Args[0] == "stop") &&
			(len(event.Args) != 2 || event.Args[1] == existingRunID || len(event.Args[1]) != 64) {
			t.Fatalf("unsafe cleanup: %q", event.Args)
		}
	}

	return subjects[1:]
}

func TestRunFreshInvocationsAndStreams(t *testing.T) {
	binary := forwardingBinary(t)
	child := []string{"tool", "--profile", "arg with spaces", "", "--", "--rm", "$(not a shell)"}
	command, state := freshProcess(t, binary, "streams", append([]string{"--"}, child...)...)
	command.Stdin = strings.NewReader("from stdin\n")
	var stdout, stderr bytes.Buffer
	command.Stdout, command.Stderr = &stdout, &stderr
	err := command.Run()
	var exit *exec.ExitError

	if !errors.As(err, &exit) || exit.ExitCode() != 27 || stdout.String() != "from stdin\n" || stderr.String() != "child stderr\n" {
		t.Fatalf("status or streams: %v stdout=%q stderr=%q", err, &stdout, &stderr)
	}

	first := assertFreshDisposition(t, state, "exited")[0]

	repeat := exec.Command(binary, append([]string{"run", "--"}, child...)...)
	repeat.Dir, repeat.Env = command.Dir, append(command.Env, "FRESH_MODE=success")

	if output, err := repeat.Output(); err != nil || string(output) != "child stdout\n" {
		t.Fatalf("second invocation: %v %q", err, output)
	}

	targets := assertFreshDisposition(t, state, "exited", "exited")

	if first.ID == targets[1].ID || reflect.DeepEqual(first.Config.Labels, targets[1].Config.Labels) {
		t.Fatalf("two invocations reused ownership: %+v", targets)
	}

	var execIDs []string

	for _, event := range freshEvents(t, state) {
		if event.Tool != "devcontainer" || event.Args[0] != "exec" {
			continue
		}

		boundary := slices.Index(event.Args, "--")

		if boundary < 0 || !slices.Equal(event.Args[boundary+1:], child) {
			t.Fatalf("child argv changed: %q", event.Args)
		}

		execIDs = append(execIDs, optionValue(event.Args, "--container-id"))
	}

	if !slices.Equal(execIDs, []string{first.ID, targets[1].ID}) {
		t.Fatalf("exec did not track fresh exact IDs: %q", execIDs)
	}
}

func TestRunWithOverlayPreservesCommandAndOwnership(t *testing.T) {
	binary := forwardingBinary(t)
	child := []string{"tool", "--overlay", "arg with spaces", "", "--", "--rm", "$(not a shell)"}

	for _, scenario := range []struct {
		name    string
		flags   []string
		states  []string
		actions []string
	}{
		{name: "retain", states: []string{"exited"}, actions: []string{"stop"}},
		{name: "remove", flags: []string{"--rm"}, actions: []string{"stop", "rm"}},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			const project = `{"image":"ordinary-project-image"}`
			const overlay = `{"features":{"opaque:overlay-marker":{"label":"selected overlay"}}}`
			args := append([]string{"--overlay", "./overlay"}, scenario.flags...)
			args = append(args, "--")
			args = append(args, child...)
			command, state := freshProcess(t, binary, "streams", args...)
			projectPath := projectFile(t, command.Dir, ".devcontainer.json", project)
			overlayPath := projectFile(t, command.Dir, "overlay/devcontainer.json", overlay)
			var stdout, stderr bytes.Buffer

			command.Stdin = strings.NewReader("from stdin\n")
			command.Stdout, command.Stderr = &stdout, &stderr

			err := command.Run()
			var exit *exec.ExitError

			if !errors.As(err, &exit) || exit.ExitCode() != 27 {
				t.Fatalf("child status changed: %v; stderr=%q", err, &stderr)
			}

			if stdout.String() != "from stdin\n" || stderr.String() != "child stderr\n" {
				t.Fatalf("streams changed: stdout=%q stderr=%q", &stdout, &stderr)
			}

			var definition runDefinition

			readFreshJSON(state+".definition", &definition)
			expectedFeatures := map[string]any{"opaque:overlay-marker": map[string]any{"label": "selected overlay"}}

			if definition.Image != "ordinary-project-image" || !reflect.DeepEqual(definition.Features, expectedFeatures) {
				t.Fatalf("native launch did not preserve project and apply overlay: %+v", definition)
			}

			for file, want := range map[string]string{projectPath: project, overlayPath: overlay} {
				if data, err := os.ReadFile(file); err != nil || string(data) != want {
					t.Fatalf("source changed: %s: %v", file, err)
				}
			}

			const freshID = "0000000000000000000000000000000000000000000000000000000000000002"
			targets := assertFreshDisposition(t, state, scenario.states...)
			var execCount int
			var actions []string

			if len(targets) != 0 && targets[0].ID != freshID {
				t.Fatalf("retained the wrong target: %+v", targets)
			}

			for _, event := range freshEvents(t, state) {
				if slices.Contains(event.Args, existingRunID) {
					t.Fatalf("addressed the unrelated target: %+v", event)
				}

				switch event.Args[0] {
				case "exec":
					execCount++
					boundary := slices.Index(event.Args, "--")

					if event.Tool != "devcontainer" || optionValue(event.Args, "--container-id") != freshID ||
						boundary < 0 || !slices.Equal(event.Args[boundary+1:], child) {
						t.Fatalf("wrong exec target or child argv: %+v", event)
					}

					t.Logf("exec ID=%s child argv=%q", optionValue(event.Args, "--container-id"), event.Args[boundary+1:])
				case "stop", "rm":
					if event.Tool != "podman" || !slices.Equal(event.Args, []string{event.Args[0], freshID}) {
						t.Fatalf("wrong disposition target or options: %+v", event)
					}

					actions = append(actions, event.Args[0])
					t.Logf("runtime %q", event.Args)
				}
			}

			if execCount != 1 || !slices.Equal(actions, scenario.actions) {
				t.Fatalf("unexpected exec count or disposition: exec=%d actions=%q", execCount, actions)
			}

			t.Logf("native image=%q features=%v; stdout=%q stderr=%q exit=%d",
				definition.Image, definition.Features, stdout.String(), stderr.String(), exit.ExitCode())
			t.Logf("unrelated ID=%s still running and never targeted; owned targets remaining=%d", existingRunID, len(targets))
		})
	}
}

func TestRunCleanupAndLaunchFailures(t *testing.T) {
	binary := forwardingBinary(t)

	for _, scenario := range []struct {
		name, mode, config string
		status             int
		remove, child      bool
		cleanupDiagnostic  bool
		states             []string
	}{
		{name: "remove", remove: true, child: true},
		{name: "partial retain", mode: "partial", status: 42, states: []string{"exited"}},
		{name: "partial remove", mode: "partial", status: 42, remove: true},
		{name: "missing ID", mode: "missing-id", status: 1, remove: true},
		{name: "unrelated ID", mode: "wrong-id", status: 1, remove: true},
		{name: "fixed name collision", config: `{"image":"base","runArgs":["--name=existing"]}`, status: 42, remove: true},
		{name: "replacement refused", config: `{"image":"base","runArgs":["--replace","--name=existing"]}`, status: 42, remove: true},
		{name: "automatic removal refused", config: `{"image":"base","runArgs":["--rm"]}`, status: 42},
		{name: "Compose refused", config: `{"dockerComposeFile":"compose.yaml"}`, status: 42, remove: true},
		{name: "stop failure", mode: "stop-fails", status: 1, child: true, remove: true, cleanupDiagnostic: true, states: []string{"running"}},
		{name: "remove failure", mode: "remove-fails", status: 1, child: true, remove: true, cleanupDiagnostic: true, states: []string{"exited"}},
		{name: "command status wins", mode: "child-fails-stop-fails", status: 27, child: true, cleanupDiagnostic: true, states: []string{"running"}},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			args := []string{"--", "tool"}

			if scenario.remove {
				args = append([]string{"--rm"}, args...)
			}

			command, state := freshProcess(t, binary, scenario.mode, args...)

			if scenario.config != "" {
				projectFile(t, command.Dir, ".devcontainer.json", scenario.config)
			}

			output, err := command.CombinedOutput()
			requireFreshStatus(t, err, scenario.status, output)
			assertFreshDisposition(t, state, scenario.states...)

			var commands int

			for _, event := range freshEvents(t, state) {
				if event.Args[0] == "exec" {
					commands++
				}
			}

			if (commands == 1) != scenario.child || commands > 1 || bytes.Contains(output, []byte("run cleanup:")) != scenario.cleanupDiagnostic {
				t.Fatalf("unexpected child or cleanup result: commands=%d output=%q", commands, output)
			}
		})
	}
}

func requireFreshStatus(t *testing.T, err error, code int, output []byte) {
	t.Helper()

	if code == 0 && err == nil {
		return
	}

	var exit *exec.ExitError

	if !errors.As(err, &exit) || exit.ExitCode() != code {
		t.Fatalf("want exit %d, got %v: %q", code, err, output)
	}
}

func TestRunInterruptionPreservesSignalAndDisposition(t *testing.T) {
	binary := forwardingBinary(t)

	for _, scenario := range []struct {
		phase string
		sig   syscall.Signal
		rm    bool
	}{
		{"interrupt-up", syscall.SIGHUP, false},
		{"interrupt-up", syscall.SIGINT, true},
		{"interrupt-allocation", syscall.SIGTERM, true},
		{"interrupt-exec", syscall.SIGTERM, true},
		{"interrupt-exec-stop-fails", syscall.SIGHUP, true},
		{"child-signal", syscall.SIGTERM, false},
	} {
		t.Run(scenario.phase+"/"+scenario.sig.String(), func(t *testing.T) {
			args := []string{"--", "tool"}

			if scenario.rm {
				args = append([]string{"--rm"}, args...)
			}

			command, state := freshProcess(t, binary, scenario.phase, args...)
			var output bytes.Buffer
			command.Stdout, command.Stderr = &output, &output

			if err := command.Start(); err != nil {
				t.Fatal(err)
			}

			t.Cleanup(func() { _ = command.Process.Kill() })

			if scenario.phase != "child-signal" {
				deadline := time.Now().Add(5 * time.Second)

				for {
					if _, err := os.Stat(state + ".ready"); err == nil {
						break
					}

					if time.Now().After(deadline) {
						t.Fatal("controlled process did not reach interruption boundary")
					}

					time.Sleep(10 * time.Millisecond)
				}

				if err := command.Process.Signal(scenario.sig); err != nil {
					t.Fatal(err)
				}
			}

			err := command.Wait()
			var exit *exec.ExitError

			if !errors.As(err, &exit) {
				t.Fatalf("want signal %v, got %v: %q", scenario.sig, err, &output)
			}

			wait := exit.Sys().(syscall.WaitStatus)

			if !wait.Signaled() || wait.Signal() != scenario.sig {
				t.Fatalf("want signal %v, got %v: %q", scenario.sig, wait, &output)
			}

			switch {
			case scenario.phase == "interrupt-allocation":
				assertFreshDisposition(t, state)

				if !strings.Contains(output.String(), "allocation was interrupted before the engine exposed its ID") {
					t.Fatalf("uncertain disposition not reported: %q", &output)
				}
			case scenario.phase == "interrupt-exec-stop-fails":
				assertFreshDisposition(t, state, "running")

				if !strings.Contains(output.String(), "run cleanup:") {
					t.Fatalf("missing cleanup failure: %q", &output)
				}
			case scenario.rm:
				assertFreshDisposition(t, state)
			default:
				assertFreshDisposition(t, state, "exited")
			}

			var commands int

			for _, event := range freshEvents(t, state) {
				if event.Args[0] == "exec" {
					commands++
				}
			}

			startup := scenario.phase == "interrupt-up" || scenario.phase == "interrupt-allocation"

			if (startup && commands != 0) || (!startup && commands != 1) {
				t.Fatalf("unexpected command attempts after interruption: %d", commands)
			}
		})
	}
}

func TestRunSelectionAndTerminals(t *testing.T) {
	binary := forwardingBinary(t)

	for _, scenario := range []struct {
		name string
		args []string
		code int
	}{
		{"missing command", []string{"--rm", "--"}, 2},
		{"no separator", []string{"printf", "x"}, 2},
		{"nonterminal picker", []string{"--pick", "--", "tool"}, 1},
		{"existing target", []string{"--idLabel=anything=old", "--", "tool"}, 2},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			command, state := freshProcess(t, binary, "", scenario.args...)
			output, err := command.CombinedOutput()
			requireFreshStatus(t, err, scenario.code, output)

			if len(freshEvents(t, state)) != 0 {
				t.Fatal("rejected input reached the CLI or engine")
			}

			assertFreshDisposition(t, state)
		})
	}

	t.Run("untested native version", func(t *testing.T) {
		pin := overlayprofiles.SupportedDevContainerCLI()
		older, _, _ := clitest.ReleaseNeighbors(t, pin)
		command, state := freshProcess(t, binary, "untested-cli", "--", "tool")

		command.Env = append(command.Env, "TEST_CLI_VERSION="+older)
		var stdout, stderr bytes.Buffer
		command.Stdout, command.Stderr = &stdout, &stderr
		err := command.Run()
		requireFreshStatus(t, err, 0, stderr.Bytes())

		if stdout.String() != "child stdout\n" || strings.Count(stderr.String(), "Warning:") != 1 ||
			!strings.Contains(stderr.String(), older) || !strings.Contains(stderr.String(), pin) {
			t.Fatalf("stdout=%q stderr=%q", &stdout, &stderr)
		}

		events := freshEvents(t, state)
		launched := slices.ContainsFunc(events, func(event runEvent) bool {
			return event.Tool == "devcontainer" && event.Args[0] == "up"
		})

		if !launched {
			t.Fatalf("native launch did not follow admission: %v", events)
		}

		assertFreshDisposition(t, state, "exited")
	})

	t.Run("picker cancellation", func(t *testing.T) {
		command, state := freshProcess(t, binary, "", "--pick", "--", "tool")
		projectFile(t, command.Dir, "another/.devcontainer.json", `{"image":"second"}`)
		transcript, err := terminalSelectionFor(t, command, "\x03", "Select project configuration")

		if err == nil || !strings.Contains(transcript, "selection cancelled") || len(freshEvents(t, state)) != 0 {
			t.Fatalf("selection cancellation: %v %q", err, transcript)
		}

		assertFreshDisposition(t, state)
	})

	t.Run("project before overlay profile", func(t *testing.T) {
		command, state := freshProcess(t, binary, "", "--pick", "--rm", "--", "tool")
		projectFile(t, command.Dir, "another/.devcontainer.json", `{"name":"Another","image":"selected-project"}`)
		home := strings.TrimPrefix(command.Env[1], "HOME=")
		projectFile(t, home, "devcorator/overlay-profiles/first/devcontainer.json", `{"name":"First","features":{}}`)
		projectFile(t, home, "devcorator/overlay-profiles/second/devcontainer.json", `{"name":"Second","features":{"opaque:profile":{}}}`)
		var stdout bytes.Buffer
		command.Stdout = &stdout

		transcript, err := terminalChoices(t, command, []terminalInput{
			{"Select project configuration", "\x1b[B\r"},
			{"Select overlay profile", "\x1b[B\r"},
		})

		if err != nil || stdout.String() != "child stdout\n" {
			t.Fatalf("picker order/child: %v stdout=%q terminal=%q", err, &stdout, transcript)
		}

		var definition runDefinition
		readFreshJSON(state+".definition", &definition)

		if definition.Image != "selected-project" || definition.Features["opaque:profile"] == nil {
			t.Fatalf("wrong selected configuration/profile: %+v (%q)", definition, transcript)
		}

		assertFreshDisposition(t, state)
	})

	t.Run("child terminals", func(t *testing.T) {
		command, state := freshProcess(t, binary, "tty", "--rm", "--", "tool")
		command.Env = append(command.Env, "ENDPOINT_TTY=1", "TERM=xterm")
		master, err := pty.Start(command)

		if err != nil {
			t.Fatal(err)
		}

		t.Cleanup(func() { _ = master.Close(); _ = command.Process.Kill() })
		done := make(chan string, 1)

		go func() {
			data, _ := io.ReadAll(master)
			done <- string(data)
		}()

		select {
		case output := <-done:
			if err := command.Wait(); err != nil || !strings.Contains(output, "tty:true/true/true") {
				t.Fatalf("child TTY: %v %q", err, output)
			}
		case <-time.After(10 * time.Second):
			t.Fatal("child terminal did not close")
		}

		assertFreshDisposition(t, state)
	})
}

func TestRunOverlayMissingProjectDefinition(t *testing.T) {
	if os.Getenv("NATIVE_LOOKUP_LIVE") != "1" {
		t.Skip("set NATIVE_LOOKUP_LIVE=1 inside the development container")
	}

	native, err := exec.LookPath("devcontainer")

	if err != nil {
		t.Fatal(err)
	}

	binary := forwardingBinary(t)
	workspace := filepath.Join(t.TempDir(), "selected project")
	marker := filepath.Join(workspace, "child-ran")
	profile := t.TempDir()

	if err := os.Mkdir(workspace, 0700); err != nil {
		t.Fatal(err)
	}

	projectFile(t, profile, "devcontainer.json", `{"features":{}}`)
	command, state := freshProcess(t, binary, "guard-native-lookup", "--workspace-folder", workspace, "--overlay", profile,
		"--", "/bin/sh", "-c", `: > "$1"`, "child", marker)

	path := os.Getenv("PATH")
	command.Env = append(command.Env, "FRESH_NATIVE_CLI="+native, "FRESH_NATIVE_PATH="+path)
	lookup := exec.Command(native, "read-configuration", "--workspace-folder", workspace)
	lookup.Dir = command.Dir
	lookup.Env = append(command.Env, "PATH="+path)

	var nativeOut, nativeErr, stdout, stderr bytes.Buffer

	lookup.Stdout, lookup.Stderr = &nativeOut, &nativeErr
	nativeStatus := freshLookupExit(t, lookup)
	command.Stdout, command.Stderr = &stdout, &stderr
	status := freshLookupExit(t, command)

	if status != nativeStatus || stdout.Len() != 0 || nativeOut.Len() != 0 {
		t.Errorf("native status or streams changed: native=%d stdout=%q; wrapper=%d stdout=%q", nativeStatus, &nativeOut, status, &stdout)
	}

	_, markerErr := os.Stat(marker)

	if !errors.Is(markerErr, os.ErrNotExist) {
		t.Errorf("child marker was not absent: %v", markerErr)
	}

	_, nativeDiagnostic, hasTimestamp := strings.Cut(nativeErr.String(), "] ")

	if !hasTimestamp || nativeDiagnostic == "" || !strings.Contains(stderr.String(), nativeDiagnostic) {
		t.Errorf("native stderr not preserved: native=%q wrapper=%q", &nativeErr, &stderr)
	}

	var nativeOps []string

	for _, event := range freshEvents(t, state) {
		if event.Tool == "devcontainer" {
			nativeOps = append(nativeOps, event.Args[0])
		} else if event.Args[0] != "info" && event.Args[0] != "ps" {
			t.Errorf("unexpected engine operation: %v", event)
		}
	}

	if !slices.Equal(nativeOps, []string{"--version", "read-configuration"}) {
		t.Errorf("expected admission and lookup only (no startup or exec): %v", nativeOps)
	}

	t.Logf("native=%d stderr=%q; wrapper=%d stdout=%q stderr=%q; native operations=%v; child marker absent=%t",
		nativeStatus, &nativeErr, status, &stdout, &stderr, nativeOps, errors.Is(markerErr, os.ErrNotExist))

	if !strings.Contains(stderr.String(), workspace) || !strings.Contains(stderr.String(), "--config") {
		t.Errorf("expected default stderr guidance naming the workspace and --config, got %q", &stderr)
	}
}

func TestRunOverlayMalformedDefinitionPreservesNativeError(t *testing.T) {
	binary := forwardingBinary(t)
	command, state := freshProcess(t, binary, "", "--workspace-folder", ".", "--overlay", "./profile",
		"--", "child")

	projectFile(t, command.Dir, ".devcontainer.json", `{malformed`)
	projectFile(t, command.Dir, "profile/devcontainer.json", `{"features":{}}`)

	var stdout, stderr bytes.Buffer

	command.Stdout, command.Stderr = &stdout, &stderr
	status := freshLookupExit(t, command)

	if status != 37 || stdout.Len() != 0 || stderr.String() != "native lookup failure\n" {
		t.Errorf("native error changed: status=%d stdout=%q stderr=%q", status, &stdout, &stderr)
	}

	var nativeCalls [][]string

	for _, event := range freshEvents(t, state) {
		if event.Tool == "devcontainer" && event.Args[0] != "--version" {
			nativeCalls = append(nativeCalls, event.Args)
		}
	}

	want := []string{"read-configuration", "--workspace-folder", command.Dir}

	if len(nativeCalls) != 1 || !slices.Equal(nativeCalls[0], want) {
		t.Fatalf("expected only native lookup %q, got %q", want, nativeCalls)
	}

	t.Logf("native lookup=%q status=%d stdout=%q stderr=%q", nativeCalls[0], status, &stdout, &stderr)
}

func freshLookupExit(t *testing.T, command *exec.Cmd) int {
	t.Helper()
	err := command.Run()
	var exit *exec.ExitError

	if !errors.As(err, &exit) || exit.ExitCode() <= 0 {
		t.Fatalf("expected nonzero exit from %q, got %v", command.Args, err)
	}

	return exit.ExitCode()
}

func TestRunExplicitDefinitionAndOverlayForwarding(t *testing.T) {
	binary := forwardingBinary(t)

	for _, customized := range []bool{false, true} {
		t.Run(fmt.Sprint(customized), func(t *testing.T) {
			args := []string{"--workspace-folder", "./selected workspace", "--config", "./external/.devcontainer.json",
				"--override-config", "./external/override.json", "--log-level=trace", "--rm"}

			if customized {
				args = append(args, "--overlay", "./profile", "--additional-features", `{"opaque:additional":{}}`)
			}

			command, state := freshProcess(t, binary, "", append(args, "--", "tool")...)
			workspace := filepath.Join(command.Dir, "selected workspace")
			source := `{"image":"original-image"}`
			override := `{"image":"selected-image","runArgs":["--name=available"],"workspaceFolder":"/work"}`
			originalPath := projectFile(t, command.Dir, "external/.devcontainer.json", source)
			overridePath := projectFile(t, command.Dir, "external/override.json", override)
			lockPath := projectFile(t, filepath.Dir(originalPath), ".devcontainer-lock.json", `{"features":{}}`)
			profile := `{"features":{"./marker":{}},"mounts":["source=cache,target=/cache,type=volume"]}`
			profilePath := projectFile(t, command.Dir, "profile/devcontainer.json", profile)
			projectFile(t, command.Dir, "profile/marker/devcontainer-feature.json", `{"id":"marker"}`)
			workspaceFile := projectFile(t, workspace, "contents", "workspace bytes")
			settings := `{"dockerPath":"configured-engine","dockerComposePath":"configured-compose"}`
			settingsPath := projectFile(t, strings.TrimPrefix(command.Env[1], "HOME="), "devcorator/config.jsonc", settings)

			if output, err := command.CombinedOutput(); err != nil {
				t.Fatalf("selected launch: %v %q", err, output)
			}

			assertFreshDisposition(t, state)
			var definition runDefinition

			readFreshJSON(state+".definition", &definition)

			if definition.Image != "selected-image" {
				t.Fatalf("wrong native launch definition: %+v", definition)
			}

			if customized && (len(definition.Features) != 2 || definition.Features["opaque:additional"] == nil ||
				!slices.Equal(definition.Mounts, []string{"source=cache,target=/cache,type=volume"})) {
				t.Fatalf("profile and additional Feature delegation changed: %+v", definition)
			}

			if !customized && (len(definition.Features) != 0 || len(definition.Mounts) != 0) {
				t.Fatalf("unexpected customization: %+v", definition)
			}

			var sawUp, sawExec, sawConfiguredEngine bool

			for _, event := range freshEvents(t, state) {
				switch event.Args[0] {
				case "up":
					sawUp = slices.Contains(event.Args, "--log-level=trace")

					if !customized && (optionValue(event.Args, "--workspace-folder") != "./selected workspace" ||
						optionValue(event.Args, "--config") != "./external/.devcontainer.json" ||
						optionValue(event.Args, "--override-config") != "./external/override.json" ||
						!slices.Contains(event.Args, "--frozen-lockfile")) {
						t.Fatalf("plain native selectors changed: %q", event.Args)
					}
				case "exec":
					sawExec = optionValue(event.Args, "--docker-path") == "configured-engine" &&
						optionValue(event.Args, "--docker-compose-path") == "configured-compose"
				case "run":
					sawConfiguredEngine = event.Tool == "configured-engine"
				}
			}

			if !sawUp || !sawExec || !sawConfiguredEngine {
				t.Fatalf("forwarding did not reach selected endpoints: %v", freshEvents(t, state))
			}

			protected := map[string]string{
				originalPath: source, overridePath: override, lockPath: `{"features":{}}`,
				profilePath: profile, settingsPath: settings, workspaceFile: "workspace bytes",
			}

			for path, want := range protected {
				if data, err := os.ReadFile(path); err != nil || string(data) != want {
					t.Fatalf("selected source changed: %s: %v", path, err)
				}
			}
		})
	}
}
