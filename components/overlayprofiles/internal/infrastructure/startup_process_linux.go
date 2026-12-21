package infrastructure

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"
)

func runOwnedStartup(command *exec.Cmd, reportStop func()) error {
	var mutex sync.Mutex
	retired := false
	cancel := command.Cancel

	command.Cancel = func() error {
		mutex.Lock()
		defer mutex.Unlock()

		if retired {
			return os.ErrProcessDone
		}

		return cancel()
	}

	if err := command.Start(); err != nil {
		return err
	}

	group := command.Process.Pid
	exitErr := observeStartupExit(group, reportStop)

	mutex.Lock()
	retired = true
	mutex.Unlock()

	if exitErr != nil {
		return errors.Join(command.Wait(), exitErr)
	}

	// Keep the exited leader unreaped until group cleanup is complete. Its PID
	// pins the group ID, even when every provider client has already exited.
	cleanupErr := stopStartupGroup(group)
	return errors.Join(command.Wait(), cleanupErr)
}

func observeStartupExit(pid int, reportStop func()) error {
	const (
		waitPID      = 1 // Linux waitid P_PID.
		childStopped = 5 // Linux siginfo_t CLD_STOPPED.
	)

	// Linux siginfo_t is 128 bytes, with si_code after the first two ints.
	var info struct {
		_    [2]int32
		code int32
		_    [29]int32
	}

	options := unix.WEXITED | unix.WNOWAIT

	if reportStop != nil {
		options |= unix.WSTOPPED
	}

	for {
		_, _, result := syscall.Syscall6(unix.SYS_WAITID, waitPID, uintptr(pid),
			uintptr(unsafe.Pointer(&info)), uintptr(options), 0, 0)

		switch result {
		case 0:
			// Leave the stop untouched. Watch only for exit after reporting it.
			if reportStop != nil && info.code == childStopped {
				reportStop()
				options &^= unix.WSTOPPED
				continue
			}

			return nil
		case syscall.EINTR:
			continue
		default:
			return fmt.Errorf("observe startup process exit: %w", result)
		}
	}
}

func stopStartupGroup(group int) error {
	if err := syscall.Kill(-group, syscall.SIGKILL); err != nil && !errors.Is(err, syscall.ESRCH) {
		return fmt.Errorf("stop startup process group: %w", err)
	}

	deadline := time.Now().Add(3 * time.Second)

	for {
		running, err := startupGroupRunning(group)

		if err != nil {
			return fmt.Errorf("verify startup process exit: %w", err)
		}

		if !running {
			return nil
		}

		if time.Now().After(deadline) {
			return fmt.Errorf("startup process group %d did not exit", group)
		}

		time.Sleep(10 * time.Millisecond)
	}
}

func startupGroupRunning(group int) (bool, error) {
	processes, err := os.ReadDir("/proc")

	if err != nil {
		return false, err
	}

	groupID := strconv.Itoa(group)

	for _, process := range processes {
		pid, err := strconv.Atoi(process.Name())

		if err != nil || pid == group {
			continue
		}

		stat, err := os.ReadFile(filepath.Join("/proc", process.Name(), "stat"))

		if err != nil {
			if errors.Is(err, os.ErrNotExist) || errors.Is(err, unix.ESRCH) {
				continue
			}

			if pgid, queryErr := syscall.Getpgid(pid); queryErr == nil && pgid == group {
				return false, err
			}

			continue
		}

		// The parenthesized command name can contain both spaces and ')'.
		text := string(stat)
		fields := strings.Fields(text[strings.LastIndexByte(text, ')')+1:])

		if len(fields) >= 3 && fields[2] == groupID && fields[0] != "Z" && fields[0] != "X" {
			return true, nil
		}
	}

	return false, nil
}
