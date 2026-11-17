package nativecli_test

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"syscall"
	"time"
	"unsafe"

	"github.com/jonathan-tyler/devcorator/tests/internal/labtest"
)

// Allocate a real Linux PTY for stderr only, keeping native JSON on a separate pipe.
func (c *campaign) terminalWarning(args []string) {
	master, err := os.OpenFile("/dev/ptmx", os.O_RDWR|syscall.O_NOCTTY, 0)

	labtest.Must(c.T, err)
	defer master.Close()

	var unlock, number uint32

	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, master.Fd(), syscall.TIOCSPTLCK, uintptr(unsafe.Pointer(&unlock)))

	if errno != 0 {
		c.T.Fatal(errno)
	}

	_, _, errno = syscall.Syscall(syscall.SYS_IOCTL, master.Fd(), syscall.TIOCGPTN, uintptr(unsafe.Pointer(&number)))

	if errno != 0 {
		c.T.Fatal(errno)
	}

	slave, err := os.OpenFile(fmt.Sprintf("/dev/pts/%d", number), os.O_RDWR|syscall.O_NOCTTY, 0)

	labtest.Must(c.T, err)
	defer slave.Close()

	ctx, cancel := context.WithTimeout(labtest.Context(), time.Minute)

	defer cancel()

	command := exec.CommandContext(ctx, c.binary, args...)
	command.Dir, command.Env = c.Repo, c.Env
	command.Stderr = slave
	command.WaitDelay = 5 * time.Second
	var stdout, terminal bytes.Buffer

	command.Stdout = &stdout
	done := make(chan error, 1)

	go func() {
		_, copyErr := io.Copy(&terminal, master)
		done <- copyErr
	}()

	started := time.Now().UTC()
	err = command.Run()
	labtest.Must(c.T, slave.Close())
	copyErr := <-done
	c.JSON("tty-command.json", map[string]any{"command": c.binary, "args": args,
		"started": started, "finished": time.Now().UTC(), "elapsed": time.Since(started).String(), "result": fmt.Sprint(err),
		"ptyReadResult": fmt.Sprint(copyErr)})

	c.Write("tty-stdout.json", stdout.Bytes(), 0600)
	c.Write("tty-stderr.txt", terminal.Bytes(), 0600)
	labtest.Must(c.T, err)
	c.Contains(terminal.String(), "\x1b[33mWarning: project options win")
}
