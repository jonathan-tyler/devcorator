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
