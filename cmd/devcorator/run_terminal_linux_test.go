package main_test

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/creack/pty"
	"golang.org/x/sys/unix"
)

func TestRunOverlayTerminalHandoff(t *testing.T) {
	binary := forwardingBinary(t)

	for _, scenario := range []struct {
		name, mode  string
		wantStatus  int
		wantCommand bool
	}{
		{"hook and command read distinct input", "startup-tty", 0, true},
		{"failed hook prevents command", "startup-tty-failure", 42, false},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			command, state := freshProcess(t, binary, scenario.mode, "--rm", "--overlay", "./overlay", "--", "tool")
			command.Env = append(command.Env, "ENDPOINT_TTY=1", "TERM=xterm", "FRESH_STARTUP_CLIENT=1")
			projectFile(t, command.Dir, "overlay/devcontainer.json", `{"features":{}}`)

			master, err := pty.Start(command)

			if err != nil {
				t.Fatal(err)
			}

			defer master.Close()
			defer command.Process.Kill()

			output := make(chan string, 1)
			done := make(chan error, 1)

			go func() {
				data, _ := io.ReadAll(master)
				output <- string(data)
			}()

			go func() { done <- command.Wait() }()

			group := awaitRunTerminal(t, state, "hook", done, output)

			if group == fmt.Sprint(command.Process.Pid) {
				t.Fatal("startup was not isolated from the caller")
			}

			client := openStartupClient(t, state)

			if startupClientExited(t, client) {
				t.Fatal("test startup client exited before the hook read")
			}

			if _, err := io.WriteString(master, "hook answer\n"); err != nil {
				t.Fatal(err)
			}

			if scenario.wantCommand {
				sendRunTerminalInput(t, master, state, "command", "command answer\n", done, output, func(group string) bool {
					return group == fmt.Sprint(command.Process.Pid)
				})
			}

			select {
			case err := <-done:
				transcript := <-output
				requireFreshStatus(t, err, scenario.wantStatus, []byte(transcript))

				if scenario.wantCommand && !strings.Contains(transcript, "tty:true/true/true") {
					t.Fatalf("command streams were not terminals: %q", transcript)
				}

				if !scenario.wantCommand && !strings.Contains(transcript, "synthetic hook failed") {
					t.Fatalf("hook failure was not reported: %q", transcript)
				}
			case <-time.After(8 * time.Second):
				t.Fatal("run did not exit after receiving input")
			}

			if !startupClientExited(t, client) {
				t.Fatalf("startup client %d still live when run returned", client.Pid)
			}

			for phase, answer := range map[string]string{"hook": "hook answer\n", "command": "command answer\n"} {
				bytes, err := os.ReadFile(state + "." + phase + ".answer")

				if phase == "command" && !scenario.wantCommand && errors.Is(err, os.ErrNotExist) {
					continue
				}

				if err != nil || string(bytes) != answer || (phase == "command" && !scenario.wantCommand) {
					t.Fatalf("%s input: got %q (%v)", phase, bytes, err)
				}
			}

			for _, event := range freshEvents(t, state) {
				if event.Args[0] == "exec" && !scenario.wantCommand {
					t.Fatal("attempted final command after a failed hook")
				}
			}

			assertFreshDisposition(t, state)
		})
	}
}

func openStartupClient(t *testing.T, state string) *os.Process {
	t.Helper()
	value, err := os.ReadFile(state + ".client")

	if err != nil {
		t.Fatal(err)
	}

	pid, err := strconv.Atoi(string(value))

	if err != nil || pid <= 0 {
		t.Fatalf("invalid fixture client identity: %q", value)
	}

	client, err := os.FindProcess(pid)

	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_ = client.Kill()
		_ = client.Release()
	})

	return client
}

func startupClientExited(t *testing.T, client *os.Process) bool {
	t.Helper()
	var ready int
	var pollErr error

	err := client.WithHandle(func(handle uintptr) {
		ready, pollErr = unix.Poll([]unix.PollFd{{Fd: int32(handle), Events: unix.POLLIN}}, 0)
	})

	if err != nil || pollErr != nil {
		t.Fatalf("observe startup client exit: handle=%v poll=%v", err, pollErr)
	}

	return ready == 1
}

func TestRunOverlayTerminalCancellation(t *testing.T) {
	binary := forwardingBinary(t)

	for _, scenario := range []struct {
		name, mode string
		remove     bool
		signal     syscall.Signal
		states     []string
	}{
		{name: "before allocation", mode: "startup-tty", remove: true, signal: syscall.SIGINT},
		{name: "remove after allocation", mode: "startup-tty-after-allocation", remove: true, signal: syscall.SIGINT},
		{name: "retain after allocation", mode: "startup-tty-after-allocation", signal: syscall.SIGINT, states: []string{"exited"}},
		{name: "direct cancellation", mode: "startup-tty-after-allocation", remove: true, signal: syscall.SIGTERM},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			args := []string{"--overlay", "./overlay", "--", "tool"}

			if scenario.remove {
				args = append([]string{"--rm"}, args...)
			}

			command, state := freshProcess(t, binary, scenario.mode, args...)
			projectFile(t, command.Dir, "overlay/devcontainer.json", `{"features":{}}`)

			master, err := pty.Start(command)

			if err != nil {
				t.Fatal(err)
			}

			defer master.Close()
			defer command.Process.Kill()

			output := make(chan string, 1)
			done := make(chan error, 1)

			go func() {
				data, _ := io.ReadAll(master)
				output <- string(data)
			}()

			go func() { done <- command.Wait() }()

			group := awaitRunTerminal(t, state, "hook", done, output)

			if group == fmt.Sprint(command.Process.Pid) {
				t.Fatal("startup was not isolated from the caller")
			}

			if scenario.signal == syscall.SIGINT {
				_, err = io.WriteString(master, "\x03")
			} else {
				err = command.Process.Signal(scenario.signal)
			}

			if err != nil {
				t.Fatal(err)
			}

			requireCanceledRun(t, done, output, scenario.signal)
			assertFreshDisposition(t, state, scenario.states...)

			for _, event := range freshEvents(t, state) {
				if event.Args[0] == "exec" {
					t.Fatal("attempted final command after startup cancellation")
				}
			}
		})
	}
}

func TestRunOverlayTerminalStartupDiagnostic(t *testing.T) {
	binary := forwardingBinary(t)
	const warning = "native startup process stopped"

	for _, scenario := range []struct {
		name, mode, marker, phase string
		resume, terminalStderr    bool
		exit                      int
		stdout                    string
	}{
		{name: "stopped hook", mode: "startup-hook-success", marker: "Running the postCreateCommand", phase: "postCreateCommand"},
		{name: "stopped without phase on job-controlled stderr", mode: "startup-tty-after-allocation", phase: "devcontainer up", terminalStderr: true},
		{name: "stopped Feature hook resumes", mode: "startup-feature-hook", marker: "Running the onCreateCommand", phase: "onCreateCommand", resume: true, stdout: "child stdout\n"},
		{name: "quiet hook succeeds", mode: "startup-hook-success", stdout: "child stdout\n"},
		{name: "hook fails", mode: "startup-hook-failure", exit: 42},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			args := []string{"--rm", "--overlay", "./overlay", "--", "tool"}

			if scenario.resume {
				args = append([]string{"--log-format", "json"}, args...)
			}

			command, state := freshProcess(t, binary, scenario.mode, args...)
			projectFile(t, command.Dir, "overlay/devcontainer.json", `{"features":{}}`)
			stdout := startupStream(t)
			stderr := startupStream(t)
			command.Stdout, command.Stderr = stdout, stderr

			if scenario.terminalStderr {
				command.Stderr = nil
			}

			master, err := pty.Start(command)

			if err != nil {
				t.Fatal(err)
			}

			transcriptDone := make(chan struct{})

			if scenario.terminalStderr {
				go func() {
					_, _ = io.Copy(stderr, master)
					close(transcriptDone)
				}()
			} else {
				close(transcriptDone)
			}

			defer func() {
				_ = master.Close()
				<-transcriptDone
			}()

			done := make(chan error, 1)
			exited := false

			go func() { done <- command.Wait() }()

			defer func() {
				if !exited {
					_ = command.Process.Signal(syscall.SIGTERM)

					select {
					case <-done:
					case <-time.After(5 * time.Second):
						_ = command.Process.Kill()
					}
				}
			}()

			var pid int

			awaitStartupObservation(t, "fixture ready and native phase visible", func() bool {
				ready, _ := os.ReadFile(state + ".hook.ready")
				pid, _ = strconv.Atoi(string(ready))
				return pid > 0 && strings.Contains(startupStreamText(t, stderr), scenario.marker)
			})

			if pid == command.Process.Pid {
				t.Fatal("fixture did not identify the native startup child")
			}

			native, err := os.FindProcess(pid)

			if err != nil {
				t.Fatal(err)
			}

			defer native.Release()

			awaitStartupObservation(t, "native child quietly waiting", func() bool { return startupChildState(pid, "S") })

			if scenario.terminalStderr {
				// Enable background-write job control after startup reaches the fixture gate.
				terminal := int(master.Fd())
				settings, err := unix.IoctlGetTermios(terminal, unix.TCGETS)

				if err != nil {
					t.Fatal(err)
				}

				settings.Lflag |= unix.TOSTOP

				if err := unix.IoctlSetTermios(terminal, unix.TCSETS, settings); err != nil {
					t.Fatal(err)
				}
			}

			if scenario.phase != "" {
				if err := native.Signal(syscall.SIGSTOP); err != nil {
					t.Fatal(err)
				}

				awaitStartupObservation(t, "kernel job-control stop", func() bool { return startupChildState(pid, "T") })
				t.Log("Observed the native child in kernel state T before cancellation.")
				awaitStartupObservation(t, "default stderr diagnostic before cancellation", func() bool {
					return strings.Contains(startupStreamText(t, stderr), warning)
				})

				text := startupStreamText(t, stderr)
				_, diagnostic, _ := strings.Cut(text, warning)

				if !strings.Contains(diagnostic, "last confirmed phase: "+scenario.phase+")") ||
					!strings.Contains(diagnostic, fmt.Sprintf("kill -TERM %d", command.Process.Pid)) ||
					!startupChildState(pid, "T") {
					t.Fatalf("missing phase or cancellation guidance, or child no longer stopped: %q", diagnostic)
				}

				t.Logf("While the child was stopped: %q", warning+diagnostic)

				if scenario.resume {
					if err := native.Signal(syscall.SIGCONT); err != nil {
						t.Fatal(err)
					}
				} else if err := command.Process.Signal(syscall.SIGTERM); err != nil {
					t.Fatal(err)
				}
			} else {
				select {
				case err := <-done:
					exited = true
					t.Fatalf("run exited while hook was blocked: %v", err)
				case <-time.After(200 * time.Millisecond):
				}

				if text := startupStreamText(t, stderr); strings.Contains(text, warning) {
					t.Fatalf("quiet hook produced a stop diagnostic: %q", text)
				}

				t.Log("Quiet hook produced no stopped-process diagnostic before input.")
			}

			canceled := scenario.phase != "" && !scenario.resume

			if !canceled {
				if _, err := io.WriteString(master, "hook answer\n"); err != nil {
					t.Fatal(err)
				}
			}

			select {
			case err := <-done:
				exited = true
				text := startupStreamText(t, stderr)

				if canceled {
					var exit *exec.ExitError

					if !errors.As(err, &exit) || exit.Sys().(syscall.WaitStatus).Signal() != syscall.SIGTERM {
						t.Fatalf("expected cancellation: %v %q", err, text)
					}
				} else {
					requireFreshStatus(t, err, scenario.exit, []byte(text))

					if scenario.exit != 0 && !strings.Contains(text, "synthetic hook failed") {
						t.Fatalf("missing native hook diagnostic: %q", text)
					}
				}

				wantWarnings := 0

				if scenario.phase != "" {
					wantWarnings = 1
				}

				if count := strings.Count(text, warning); count != wantWarnings {
					t.Fatalf("got %d stop diagnostics, want %d: %q", count, wantWarnings, text)
				}

				if actual := startupStreamText(t, stdout); actual != scenario.stdout {
					t.Fatalf("stdout: got %q, want %q", actual, scenario.stdout)
				}
			case <-time.After(8 * time.Second):
				t.Fatal("run did not exit")
			}

			var starts, commands int

			for _, event := range freshEvents(t, state) {
				if event.Tool == "devcontainer" {
					switch event.Args[0] {
					case "up":
						starts++
					case "exec":
						commands++
					}
				}
			}

			wantCommands := 0

			if !canceled && scenario.exit == 0 {
				wantCommands = 1
			}

			if starts != 1 || commands != wantCommands {
				t.Fatalf("unexpected native startup or command count: up=%d exec=%d", starts, commands)
			}

			assertFreshDisposition(t, state)
			t.Log("Verified stdout, native exit behavior and invocation-only --rm cleanup.")
		})
	}
}

func startupStream(t *testing.T) *os.File {
	t.Helper()
	stream, err := os.CreateTemp(t.TempDir(), "stream")

	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = stream.Close() })
	return stream
}

func startupStreamText(t *testing.T, stream *os.File) string {
	t.Helper()
	data, err := os.ReadFile(stream.Name())

	if err != nil {
		t.Fatal(err)
	}

	return string(data)
}

func startupChildState(pid int, state string) bool {
	data, err := os.ReadFile(fmt.Sprintf("/proc/%d/status", pid))
	return err == nil && strings.Contains(string(data), "\nState:\t"+state+" ")
}

func awaitStartupObservation(t *testing.T, description string, seen func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)

	for !seen() {
		if time.Now().After(deadline) {
			t.Fatalf("did not observe %s", description)
		}

		time.Sleep(10 * time.Millisecond)
	}
}

func sendRunTerminalInput(t *testing.T, terminal *os.File, state, phase, input string, done <-chan error, output <-chan string, groupOK func(string) bool) {
	t.Helper()
	group := awaitRunTerminal(t, state, phase, done, output)

	if !groupOK(group) {
		t.Fatalf("%s unexpectedly in process group %s", phase, group)
	}

	if _, err := io.WriteString(terminal, input); err != nil {
		t.Fatal(err)
	}
}

func awaitRunTerminal(t *testing.T, state, phase string, done <-chan error, output <-chan string) string {
	t.Helper()
	tick := time.NewTicker(10 * time.Millisecond)
	deadline := time.NewTimer(8 * time.Second)

	defer tick.Stop()
	defer deadline.Stop()

	for {
		select {
		case err := <-done:
			t.Fatalf("run exited before %s read: %v %q", phase, err, <-output)
		case <-deadline.C:
			t.Fatalf("%s did not reach the terminal read", phase)
		case <-tick.C:
			group, err := os.ReadFile(state + "." + phase + ".ready")

			if err == nil && len(group) != 0 {
				return string(group)
			}
		}
	}
}

func requireCanceledRun(t *testing.T, done <-chan error, output <-chan string, want syscall.Signal) {
	t.Helper()

	select {
	case err := <-done:
		var exit *exec.ExitError

		if errors.As(err, &exit) {
			if wait, ok := exit.Sys().(syscall.WaitStatus); ok && wait.Signaled() && wait.Signal() == want {
				return
			}
		}

		t.Fatalf("run did not propagate %v: %v %q", want, err, <-output)
	case <-time.After(8 * time.Second):
		t.Fatal("run did not exit after startup cancellation")
	}
}
