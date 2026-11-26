package workspacelifecycle_test

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"os/exec"
	"sort"
	"strings"
	"syscall"
	"time"

	"github.com/creack/pty"
	"github.com/jonathan-tyler/devcorator/tests/internal/labtest"
)

func terminal(s *scene) {
	for _, action := range []string{"exec", "stop", "down"} {
		workspace, config := s.project("terminal " + action)
		first := s.raw(action+"-one", workspace, config, nil)
		second := s.raw(action+"-two", workspace, config, nil)
		unknown := s.raw(action+"-unknown-config", workspace, "", nil)
		ids := []string{first, second}

		sort.Strings(ids)
		settings := s.Snapshot(s.Path("settings"))
		before := s.states()
		args := []string{action}

		if action == "exec" {
			args = append(args, "sh", "-c", "cat /tmp/exact-id; printf selected > /tmp/child-executed")
		}

		out, transcript, err := s.pick("no-opt-in-"+action, workspace, "", nil, args...)

		if err == nil || out != "" || strings.Contains(transcript, "Select workspace container") {
			s.T.Fatalf("terminal ambiguity must reject without a picker: %v stdout=%q terminal=%q", err, out, transcript)
		}

		s.Equal(s.states(), before)
		s.Equal(s.Snapshot(s.Path("settings")), settings)
		s.reject("nonterminal-opt-in-"+action, workspace, append([]string{action, "--pick"}, args[1:]...)...)
		args = append([]string{action, "--pick"}, args[1:]...)
		out, transcript, err = s.pick("cancel-"+action, workspace, "\x03", nil, args...)

		if err == nil || out != "" {
			s.T.Fatalf("cancel %s: %v stdout=%q", action, err, out)
		}

		s.Equal(s.states(), before)
		s.engine("cancel-first-no-exec", "exec", first, "test", "!", "-e", "/tmp/child-executed")
		s.engine("cancel-second-no-exec", "exec", second, "test", "!", "-e", "/tmp/child-executed")
		s.Equal(s.Snapshot(s.Path("settings")), settings)
		s.preserved("cancel-" + action)

		for _, value := range []string{first, second, workspace, config, "running", s.Owner + "-" + action + "-one", s.Owner + "-" + action + "-two"} {
			s.Contains(transcript, value)
		}

		if strings.Contains(transcript, unknown) {
			s.T.Fatal("unknown configuration was offered as a picker target")
		}

		out, _, err = s.pick("select-"+action, workspace, "\x1b[B\r", nil, args...)
		labtest.Must(s.T, err)

		switch action {
		case "exec":
			s.Equal(out, ids[1])
			s.Equal(s.engine("chosen-executed", "exec", ids[1], "cat", "/tmp/child-executed"), "selected")
			s.engine("unchosen-not-executed", "exec", ids[0], "test", "!", "-e", "/tmp/child-executed")
		case "stop":
			before[ids[1]] = "exited"
		case "down":
			before[ids[1]] = "absent"
		}

		s.Equal(s.states(), before)
		s.Equal(s.Snapshot(s.Path("settings")), settings)
		s.preserved("select-" + action)
	}

	workspace, config := s.project("stale selection")
	first := s.raw("stale-one", workspace, config, nil)
	second := s.raw("stale-two", workspace, config, nil)
	ids := []string{first, second}

	sort.Strings(ids)
	var replacement string

	out, transcript, err := s.pick("stale-down", workspace, "\x1b[B\r", func() {
		s.engine("owner-remove-selected", "rm", "-f", ids[1])
		replacement = s.raw("replacement", workspace, config, nil)
	}, "down", "--pick")

	if err == nil || out != "" {
		s.T.Fatal("disappeared selection unexpectedly succeeded")
	}

	s.Contains(transcript, "no such container")
	s.Contains(transcript, ids[1])
	s.Equal(s.inspect(ids[0]).State.Status, "running")
	s.Equal(s.inspect(replacement).State.Status, "running")
	s.preserved("stale")
}

func (s *scene) optedInExec(label, cwd, id string, selectors ...string) {
	args := append([]string{"exec", "--pick"}, selectors...)

	args = append(args, "cat", "/tmp/exact-id")
	out, transcript, err := s.pick(label, cwd, "", nil, args...)

	labtest.Must(s.T, err)
	s.Equal(out, id)

	if strings.Contains(transcript, "Select workspace container") {
		s.T.Fatal("unambiguous opt-in unexpectedly opened a picker")
	}
}

func (s *scene) streams(cwd, id string) {
	command := exec.CommandContext(labtest.Context(), s.binary, "exec", "--container-id", id, "sh", "-c", "cat; printf 'stderr-marker' >&2; exit 29")

	command.Dir = cwd
	command.Env = s.Env
	command.Stdin = strings.NewReader("literal stdin\n")

	var out, diagnostics bytes.Buffer

	command.Stdout, command.Stderr = &out, &diagnostics

	err := command.Run()
	code, ok := err.(*exec.ExitError)

	if !ok || code.ExitCode() != 29 {
		s.T.Fatalf("delegated exit status: %v", err)
	}

	s.Equal(out.String(), "literal stdin\n")
	s.Contains(diagnostics.String(), "stderr-marker")
	s.Write("streams.stdout", out.Bytes(), 0600)
	s.Write("streams.stderr", diagnostics.Bytes(), 0600)
	s.Equal(s.signaled(cwd, id, s.binary), s.signaled(cwd, id, "devcontainer"))
}

func (s *scene) signaled(cwd, id, program string) string {
	ctx, cancel := context.WithTimeout(labtest.Context(), 30*time.Second)

	defer cancel()

	command := exec.CommandContext(ctx, program, "exec", "--docker-path", "podman", "--docker-compose-path", "/usr/bin/false", "--container-id", id,
		"sh", "-c", "printf 'signal-ready\\n'; sleep 30")

	command.Dir = cwd
	command.Env = s.Env
	command.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}

	output, err := command.StdoutPipe()

	labtest.Must(s.T, err)
	labtest.Must(s.T, command.Start())

	defer func() { _ = syscall.Kill(-command.Process.Pid, syscall.SIGKILL) }()

	ready, err := bufio.NewReader(output).ReadString('\n')

	labtest.Must(s.T, err)
	s.Equal(ready, "signal-ready\n")
	labtest.Must(s.T, command.Process.Signal(syscall.SIGTERM))
	err = command.Wait()

	if err == nil || ctx.Err() != nil {
		s.T.Fatalf("delegated SIGTERM did not terminate %s: %v context=%v", program, err, ctx.Err())
	}

	result := command.ProcessState.String()

	s.Write(s.name("signal")+".txt", []byte(fmt.Sprintf("program=%q id=%s signal=SIGTERM outcome=%s\n", program, id, result)), 0600)
	return result
}

func (s *scene) tty(cwd, id string) {
	command := exec.CommandContext(labtest.Context(), s.binary, "exec", "--container-id", id, "sh", "-c", "test -t 0 && test -t 1 && test -t 2 && printf 'all-three-terminal\\n'")

	command.Dir = cwd
	command.Env = append(s.Env, "TERM=xterm-256color")

	master, err := pty.Start(command)

	labtest.Must(s.T, err)

	s.T.Cleanup(func() { _ = master.Close(); _ = command.Process.Kill() })

	done := make(chan string, 1)

	go func() {
		data, _ := io.ReadAll(master)
		done <- string(data)
	}()

	select {
	case output := <-done:
		labtest.Must(s.T, command.Wait())
		s.Contains(output, "all-three-terminal")
		s.Write("tty.terminal", []byte(output), 0600)
	case <-time.After(30 * time.Second):
		s.T.Fatal("native terminal command timed out")
	}
}

// The UI owns stdin/stderr on a controlling terminal, while product stdout stays separate.
func (s *scene) pick(label, cwd, keys string, beforeKeys func(), args ...string) (string, string, error) {
	s.T.Helper()
	master, slave, err := pty.Open()

	labtest.Must(s.T, err)

	s.T.Cleanup(func() { _ = master.Close(); _ = slave.Close() })

	command := exec.Command(s.binary, args...)

	command.Dir = cwd
	command.Env = append(s.Env, "TERM=xterm-256color")
	command.Stdin, command.Stderr = slave, slave
	command.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true, Ctty: 0}

	var out bytes.Buffer

	command.Stdout = &out

	started := time.Now().UTC()

	labtest.Must(s.T, command.Start())

	s.T.Cleanup(func() { _ = command.Process.Kill() })

	prompt := make(chan struct{}, 1)
	transcript := make(chan string, 1)

	go func() {
		var output strings.Builder
		buffer := make([]byte, 4096)
		notified := false

		for {
			count, readErr := master.Read(buffer)
			output.Write(buffer[:count])

			if !notified && strings.Contains(output.String(), "Select workspace container") {
				prompt <- struct{}{}
				notified = true
			}

			if readErr != nil {
				transcript <- output.String()
				return
			}
		}
	}()

	done := make(chan error, 1)

	go func() { done <- command.Wait() }()

	timer := time.NewTimer(45 * time.Second)

	defer timer.Stop()

	for {
		select {
		case <-prompt:
			if beforeKeys != nil {
				beforeKeys()
			}

			_, err := io.WriteString(master, keys)
			labtest.Must(s.T, err)
		case err := <-done:
			_ = slave.Close()
			text := <-transcript
			s.Write(label+".stdout", out.Bytes(), 0600)
			s.Write(label+".terminal", []byte(text), 0600)
			s.Write(label+".command.txt", []byte(fmt.Sprintf("start=%s finish=%s elapsed=%s command=%q args=%q cwd=%q keys=%q result=%v\n", started.Format(time.RFC3339), time.Now().UTC().Format(time.RFC3339), time.Since(started), s.binary, args, cwd, keys, err)), 0600)
			return out.String(), text, err
		case <-labtest.Context().Done():
			_ = command.Process.Kill()
		case <-timer.C:
			_ = command.Process.Kill()
			_ = slave.Close()
			s.T.Fatal("terminal selection timed out")
			return "", "", nil
		}
	}
}
