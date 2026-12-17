//go:build !linux

package infrastructure

import "os/exec"

func runStartupCommand(command *exec.Cmd) error {
	return command.Run()
}
