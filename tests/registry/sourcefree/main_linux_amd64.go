// Sourcefree confines the native process inside the existing lab, without another engine socket mount.
package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"unsafe"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	// Landlock is thread-scoped; the native subprocess must inherit the restricted thread's rules.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	if len(os.Args) < 4 {
		return fmt.Errorf("usage: sourcefree <binary> <repository> <native arguments...>")
	}

	repository := os.Args[2]
	directory, err := os.MkdirTemp("/tmp", "registry-sourcefree-")

	if err != nil {
		return err
	}

	defer os.RemoveAll(directory)
	content, err := os.ReadFile(os.Args[1])

	if err != nil {
		return err
	}

	if err := os.WriteFile(filepath.Join(directory, "devcorator"), content, 0755); err != nil {
		return err
	}

	if err := os.Symlink("/usr/local/bin/dev-podman", filepath.Join(directory, "podman")); err != nil {
		return err
	}

	if err := os.Chdir(directory); err != nil {
		return err
	}

	// Linux Landlock ABI 1 filesystem rights. Fail closed if the kernel cannot enforce them.
	handled := uint64((1 << 13) - 1)
	fd, _, errno := syscall.Syscall(444, uintptr(unsafe.Pointer(&handled)), unsafe.Sizeof(handled), 0)

	if errno != 0 {
		return fmt.Errorf("create filesystem confinement: %w", errno)
	}

	defer syscall.Close(int(fd))

	for _, path := range []string{"/usr", "/bin", "/lib", "/lib64", "/etc", "/proc", "/dev", "/run", "/tmp", "/home/nonroot"} {
		if repository == path || strings.HasPrefix(repository, path+"/") {
			return fmt.Errorf("source repository falls within a required runtime grant: %s", path)
		}

		parent, err := syscall.Open(path, 0x200000|syscall.O_CLOEXEC, 0)

		if err != nil {
			return err
		}

		rule := struct {
			Access  uint64
			Parent  int32
			Padding uint32
		}{Access: handled, Parent: int32(parent)}

		_, _, errno := syscall.Syscall6(445, fd, 1, uintptr(unsafe.Pointer(&rule)), 0, 0, 0)
		syscall.Close(parent)

		if errno != 0 {
			return fmt.Errorf("grant runtime filesystem %s: %w", path, errno)
		}
	}

	_, _, errno = syscall.Syscall6(syscall.SYS_PRCTL, 38, 1, 0, 0, 0, 0)

	if errno != 0 {
		return errno
	}

	_, _, errno = syscall.Syscall(446, fd, 0, 0)

	if errno != 0 {
		return fmt.Errorf("enforce filesystem confinement: %w", errno)
	}

	for _, path := range []string{repository + "/go.mod", repository + "/.git/config"} {
		file, err := os.Open(path)

		if err == nil {
			file.Close()
			return fmt.Errorf("source unexpectedly accessible: %s", path)
		}

		if !errors.Is(err, os.ErrPermission) {
			return fmt.Errorf("expected source access denial, got %w", err)
		}
	}

	fmt.Printf("Source-free process: cwd=%s source reads denied by Landlock; existing lab socket only\n", directory)
	command := exec.Command(filepath.Join(directory, "devcorator"), os.Args[3:]...)
	command.Env = append(os.Environ(), "PATH="+directory+":/usr/bin:/bin")
	command.Stdout = os.Stdout
	command.Stderr = os.Stderr
	return command.Run()
}
