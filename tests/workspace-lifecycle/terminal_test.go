package workspacelifecycle_test

import (
	"bytes"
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
		ids := []string{first, second}

		sort.Strings(ids)
		settings := s.Snapshot(s.Path("settings"))
		before := s.states()
		args := []string{action}

		if action == "exec" {
			args = append(args, "cat", "/tmp/exact-id")
		}

		out, transcript, err := s.pick("cancel-"+action, workspace, "\x03", nil, args...)

		if err == nil || out != "" {
			s.T.Fatalf("cancel %s: %v stdout=%q", action, err, out)
		}

		s.Equal(s.states(), before)
		s.Equal(s.Snapshot(s.Path("settings")), settings)
		s.preserved("cancel-" + action)

		for _, value := range []string{first, second, workspace, config, "running", s.Owner + "-" + action + "-one", s.Owner + "-" + action + "-two"} {
			s.Contains(transcript, value)
		}

		out, _, err = s.pick("select-"+action, workspace, "\x1b[B\r", nil, args...)
		labtest.Must(s.T, err)

		switch action {
		case "exec":
			s.Equal(out, ids[1])
		case "stop":
			s.Equal(s.inspect(ids[1]).State.Status, "exited")
		case "down":
			s.Equal(s.states()[ids[1]], "absent")
		}

		s.Equal(s.inspect(ids[0]).State.Status, "running")
		s.Equal(s.Snapshot(s.Path("settings")), settings)
		s.preserved("select-" + action)
	}

	workspace, config := s.project("stale selection")
	first := s.raw("stale-one", workspace, config, nil)
	second := s.raw("stale-two", workspace, config, nil)
	ids := []string{first, second}

	sort.Strings(ids)
	var replacement string

	_, transcript, err := s.pick("stale-down", workspace, "\x1b[B\r", func() {
		s.engine("owner-remove-selected", "rm", "-f", ids[1])
		replacement = s.raw("replacement", workspace, config, nil)
	}, "down")

	if err == nil {
		s.T.Fatal("disappeared selection unexpectedly succeeded")
	}

	s.Contains(transcript, "disappeared")
	s.Equal(s.inspect(ids[0]).State.Status, "running")
	s.Equal(s.inspect(replacement).State.Status, "running")
	s.preserved("stale")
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
