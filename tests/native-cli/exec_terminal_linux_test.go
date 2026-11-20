package nativecli_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"syscall"
	"time"

	"github.com/creack/pty"
	"github.com/jonathan-tyler/devcorator/tests/internal/labtest"
)

// Native exec allocates its child terminal only when stdin and stdout are terminals.
func (c *campaign) execTerminal(name, program string, args []string) string {
	ctx, cancel := context.WithTimeout(labtest.Context(), time.Minute)

	defer cancel()

	command := exec.CommandContext(ctx, program, args...)

	command.Dir, command.Env = c.Repo, append(c.Env, "TERM=xterm-256color")
	command.WaitDelay = 5 * time.Second
	started := time.Now().UTC()
	terminal, err := pty.Start(command)

	labtest.Must(c.T, err)
	defer terminal.Close()

	stopRead := context.AfterFunc(ctx, func() { _ = terminal.Close() })

	defer stopRead()

	transcript, readErr := io.ReadAll(terminal)
	err = command.Wait()
	c.JSON(name+"-command.json", map[string]any{"command": program, "args": args,
		"started": started, "finished": time.Now().UTC(), "elapsed": time.Since(started).String(),
		"result": fmt.Sprint(err), "readResult": fmt.Sprint(readErr)})
	c.Write(name+"-terminal.txt", transcript, 0600)
	labtest.Must(c.T, err)

	if readErr != nil && !errors.Is(readErr, syscall.EIO) {
		c.T.Fatal(readErr)
	}

	return string(transcript)
}
