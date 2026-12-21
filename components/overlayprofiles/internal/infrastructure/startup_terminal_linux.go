package infrastructure

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/unix"
)

func runStartupCommand(command *exec.Cmd, phase string) (err error) {
	terminal := int(os.Stdin.Fd())
	caller := syscall.Getpgrp()
	foreground, queryErr := unix.IoctlGetInt(terminal, unix.TIOCGPGRP)

	if queryErr != nil || foreground != caller {
		return runOwnedStartup(command, nil)
	}

	// The child sets its foreground group between fork and exec, before a
	// native hook can read the terminal.
	command.SysProcAttr.Foreground = true
	command.SysProcAttr.Ctty = terminal

	defer func() {
		if restoreErr := restoreStartupTerminal(terminal, caller, command.Process); restoreErr != nil {
			err = errors.Join(err, fmt.Errorf("restore startup terminal: %w", restoreErr))
		}
	}()

	var reportStop func()

	if phase != "" && command.Stderr != nil {
		diagnostics := &startupDiagnostics{output: command.Stderr, phase: phase}
		command.Stderr = diagnostics
		reportStop = diagnostics.reportStopped
	}

	return runOwnedStartup(command, reportStop)
}

func restoreStartupTerminal(terminal, caller int, child *os.Process) error {
	foreground, err := unix.IoctlGetInt(terminal, unix.TIOCGPGRP)

	if err != nil || foreground == caller {
		return err
	}

	// A vanished group is possible if fork handed off the terminal but exec
	// failed. Do not reclaim it from a different live foreground group.
	if foreground > 0 && (child == nil || foreground != child.Pid) {
		if probeErr := syscall.Kill(-foreground, 0); !errors.Is(probeErr, syscall.ESRCH) {
			return fmt.Errorf("terminal belongs to another process group")
		}
	}

	return withSIGTTOUBlocked(func() error {
		return unix.IoctlSetPointerInt(terminal, unix.TIOCSPGRP, caller)
	})
}

// Keep wrapper terminal operations from stopping the caller after foreground
// handoff. Do not change the process-wide disposition or child handling.
func withSIGTTOUBlocked(operation func() error) (err error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	const (
		blockSignalMask = 0
		setSignalMask   = 2
	)

	blocked := uint64(1) << (syscall.SIGTTOU - 1)
	var previous uint64

	_, _, errno := syscall.RawSyscall6(syscall.SYS_RT_SIGPROCMASK, blockSignalMask,
		uintptr(unsafe.Pointer(&blocked)), uintptr(unsafe.Pointer(&previous)), unsafe.Sizeof(blocked), 0, 0)

	if errno != 0 {
		return errno
	}

	defer func() {
		_, _, restoreErr := syscall.RawSyscall6(syscall.SYS_RT_SIGPROCMASK, setSignalMask,
			uintptr(unsafe.Pointer(&previous)), 0, unsafe.Sizeof(previous), 0, 0)

		if restoreErr != 0 {
			err = errors.Join(err, restoreErr)
		}
	}()

	return operation()
}
