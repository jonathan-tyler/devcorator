package nativecli_test

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"syscall"
	"time"

	"github.com/creack/pty"
	"github.com/jonathan-tyler/devcorator/tests/internal/labtest"
)

func (c *campaign) projectTerminal(name string, args []string, keys string) (string, string, error) {
	master, slave, err := pty.Open()

	labtest.Must(c.T, err)
	defer master.Close()
	defer slave.Close()

	ctx, cancel := context.WithTimeout(labtest.Context(), time.Minute)

	defer cancel()

	command := exec.CommandContext(ctx, c.binary, args...)
	command.Dir, command.Env = c.Repo, append(c.Env, "TERM=xterm-256color")
	command.Stdin, command.Stderr = slave, slave
	command.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true, Ctty: 0}
	command.WaitDelay = 5 * time.Second
	var stdout bytes.Buffer

	command.Stdout = &stdout
	started := time.Now().UTC()

	labtest.Must(c.T, command.Start())
	done := make(chan string, 1)

	go func() {
		var transcript strings.Builder
		buffer := make([]byte, 4096)
		sent := false

		for {
			count, readErr := master.Read(buffer)
			transcript.Write(buffer[:count])

			if !sent && strings.Contains(transcript.String(), "Select project configuration") {
				_, _ = io.WriteString(master, keys)
				sent = true
			}

			if readErr != nil {
				done <- transcript.String()
				return
			}
		}
	}()

	err = command.Wait()
	labtest.Must(c.T, slave.Close())
	transcript := <-done

	c.JSON(name+"-command.json", map[string]any{"command": c.binary, "args": args, "cwd": c.Repo,
		"keys": fmt.Sprintf("%q", keys), "started": started, "finished": time.Now().UTC(),
		"elapsed": time.Since(started).String(), "result": fmt.Sprint(err)})
	c.Write(name+"-stdout.json", stdout.Bytes(), 0600)
	c.Write(name+"-terminal.txt", []byte(transcript), 0600)
	return stdout.String(), transcript, err
}
