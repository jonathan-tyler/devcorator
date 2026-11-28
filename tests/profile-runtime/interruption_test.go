package profileruntime_test

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/jonathan-tyler/devcorator/tests/internal/labtest"
)

func TestInterruptedTargetCleanup(t *testing.T) {
	l := labtest.Open(t, os.Getenv("OVERLAY_PROFILE_PROOF_DIR")+"-interruption", os.Getenv("TEST_RUN_PREFIX")+"-interrupt")

	labtest.Must(t, os.Mkdir(l.Dir, 0700))
	l.Write("interruption-registry-auth.json", []byte("{}\n"), 0600)
	l.Setenv("REGISTRY_AUTH_FILE", l.Path("interruption-registry-auth.json"))
	l.Run("interrupt-base", "podman", "pull", labtest.Base)

	sentinel := strings.TrimSpace(l.Run("interrupt-sentinel", "podman", "create", "--name", l.Owner+"-sentinel", "--label", "devcorator.test-consumer="+os.Getenv("TEST_RUN_PREFIX"), labtest.Base))

	t.Cleanup(func() {
		l.Equal(l.Cleanup("podman", "inspect", "--format", "{{.State.Status}}", sentinel), "created")
		l.Cleanup("podman", "rm", sentinel)
	})

	binary, err := os.Executable()

	labtest.Must(t, err)

	output, err := os.Create(l.Path("interruption-child.log"))

	labtest.Must(t, err)
	defer output.Close()

	ctx, cancel := context.WithTimeout(labtest.Context(), time.Minute)

	defer cancel()

	child := exec.CommandContext(ctx, binary, "-test.run=^TestInterruptCleanupChild$", "-test.v")

	child.Env = append(l.Env, "DEVCORATOR_INTERRUPT_CHILD=1")
	child.Stdout, child.Stderr = output, output
	labtest.Must(t, child.Start())

	t.Cleanup(func() { _ = child.Process.Kill() })

	deadline := time.Now().Add(30 * time.Second)
	var id string

	for time.Now().Before(deadline) {
		data, err := os.ReadFile(l.Path("interruption-target.txt"))

		if err == nil {
			id = strings.TrimSpace(string(data))
			break
		}

		time.Sleep(100 * time.Millisecond)
	}

	if len(id) != 64 {
		t.Fatal("interruption child did not record an exact running target ID")
	}

	l.Equal(strings.TrimSpace(l.Run("interrupt-before", "podman", "inspect", "--format", "{{.State.Status}}", id)), "running")
	labtest.Must(t, child.Process.Signal(syscall.SIGTERM))
	err = child.Wait()

	var exit *exec.ExitError

	if !errors.As(err, &exit) || exit.ExitCode() != 143 {
		t.Fatalf("interrupted scenario: got %v; want catchable TERM exit 143", err)
	}

	l.Equal(strings.TrimSpace(l.Run("interrupt-after", "podman", "ps", "-aq", "--no-trunc", "--filter", "id="+id)), "")
	l.Contains(string(l.Read("interruption-child.log")), "PASS: TestInterruptCleanupChild")
	t.Logf("catchable interruption removed exact owned target %s", id)
}

func TestInterruptCleanupChild(t *testing.T) {
	if os.Getenv("DEVCORATOR_INTERRUPT_CHILD") != "1" {
		t.Skip("invoked only by interruption parent")
	}

	l := labtest.Open(t, os.Getenv("OVERLAY_PROFILE_PROOF_DIR")+"-interruption", os.Getenv("TEST_RUN_PREFIX")+"-interrupt")
	id := strings.TrimSpace(l.Run("interrupt-create", "podman", "create", "--name", l.Owner, "--label", "devcorator.test-consumer="+os.Getenv("TEST_RUN_PREFIX"), "--entrypoint", "/bin/sleep", labtest.Base, "600"))

	t.Cleanup(func() { l.Cleanup("podman", "rm", "-f", id) })
	l.Run("interrupt-start", "podman", "start", id)
	l.Write("interruption-target.txt", []byte(id+"\n"), 0600)

	// The cancelled subprocess returns normally to the test, allowing independent cleanup.
	_, _, err := l.Command(t.Context(), "interrupt-wait", "sleep", "600")

	if err == nil {
		t.Fatal("interruption did not cancel the waiting operation")
	}
}
