//go:build !linux

package infrastructure

import "os/exec"

func runStartupCommand(command *exec.Cmd, _ string) error {
	return command.Run()
}
