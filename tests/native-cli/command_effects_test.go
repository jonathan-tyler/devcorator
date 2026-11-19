package nativecli_test

import (
	"errors"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jonathan-tyler/devcorator/tests/internal/labtest"
)

func (parent *campaign) commandEffects(t *testing.T) {
	c := parent.with(t)
	workspace, config := c.reuseProject("effects")
	profileA, _ := c.markerProfile("effects-a", "installed")
	profileB, _ := c.markerProfile("effects-b", "built")
	definition := labtest.Decode[map[string]any](t, c.Read("effects project/.devcontainer/devcontainer.json"))

	definition["postCreateCommand"] = []string{"sh", "-c", "printf 'created\\n' >> /tmp/explicit-create"}
	definition["postStartCommand"] = []string{"sh", "-c", "printf 'started\\n' >> /tmp/explicit-start"}
	c.JSON("effects project/.devcontainer/devcontainer.json", definition)
	c.protect("effects-sources", workspace, profileA, profileB)
	id := c.observedUp("effects-created", c.binary, workspace, config, false, "--profile", profileA, "--skip-post-create")
	before := c.inspectSubject("effects-before", id)
	installed := c.Run("effects-installed-before", "podman", "exec", id, "cat", "/usr/local/share/native-feature-markers")
	args := []string{"--workspace-folder", workspace, "--config", config, "--docker-path", "podman", "--docker-compose-path", "/usr/bin/false"}
	read := append([]string{"read-configuration"}, args...)
	read = append(read, "--profile", profileB, "--include-features-configuration")
	out, diagnostics, err := c.Command(labtest.Context(), "effects-read", c.binary, read...)

	labtest.Must(t, err)
	configuration := labtest.Decode[struct {
		Configuration struct{ Features map[string]map[string]any }
	}](t, []byte(out))

	c.Equal(configuration.Configuration.Features[c.ref("common")]["value"], "built")
	c.noRoutineReuse(diagnostics)
	build := append([]string{"build"}, args...)
	build = append(build, "--profile", profileB, "--buildkit=never")
	out, diagnostics, err = c.Command(labtest.Context(), "effects-build", c.binary, build...)

	labtest.Must(t, err)
	built := labtest.Decode[struct {
		Outcome   string
		ImageName []string
	}](t, []byte(out))

	c.Equal(built.Outcome, "success")
	c.Equal(len(built.ImageName) > 0, true)
	c.noRoutineReuse(diagnostics)
	c.Equal(c.Run("effects-built-marker", "podman", "run", "--rm", "--label", "devcorator.test-consumer="+c.Owner,
		"--memory=128m", "--pids-limit=64", built.ImageName[0],
		"cat", "/usr/local/share/native-feature-markers"), "common:built\n")
	c.Equal(c.inspectSubject("effects-after-build", id).Image, before.Image)
	c.Equal(c.Run("effects-installed-after-build", "podman", "exec", id, "cat", "/usr/local/share/native-feature-markers"), installed)

	for _, program := range []string{"devcontainer", c.binary} {
		mode := filepath.Base(program)
		child := append([]string{"exec"}, args...)
		child = append(child, "--container-id", id, "--", "sh", "-c",
			`printf '<%s>\n' "$@"; printf 'explicit child stderr\n' >&2; exit 7`, "child", "two words", "", "--profile", "a'b\"c")
		stdout, stderr, runErr := c.Command(labtest.Context(), "effects-"+mode+"-exec", program, child...)
		var exit *exec.ExitError

		if !errors.As(runErr, &exit) || exit.ExitCode() != 7 {
			t.Fatalf("delegated child status: %v", runErr)
		}

		c.Equal(stdout, "<two words>\n<>\n<--profile>\n<a'b\"c>\n")
		c.Contains(stderr, "explicit child stderr")
		c.noRoutineReuse(stderr)
	}

	for _, program := range []string{"devcontainer", c.binary} {
		ttyArgs := append([]string{"exec"}, args...)
		ttyArgs = append(ttyArgs, "--container-id", id, "--", "sh", "-c",
			"test -t 0 && test -t 1 && test -t 2 && printf 'terminal-intact\\n' >&2")
		terminal := c.execTerminal("effects-"+filepath.Base(program)+"-exec-tty", program, ttyArgs)

		c.Contains(terminal, "terminal-intact")
		c.noRoutineReuse(terminal)
	}

	c.Run("effects-no-hooks-before", "podman", "exec", id, "sh", "-c", "test ! -e /tmp/explicit-create && test ! -e /tmp/explicit-start")
	var effects [][]string

	for _, program := range []string{"devcontainer", c.binary} {
		mode := filepath.Base(program)
		subject := strings.TrimSpace(c.Run("effects-"+mode+"-setup-subject", "podman", "run", "-d",
			"--label", "devcorator.test-consumer="+c.Owner, "--user", "nonroot", "--memory=128m", "--pids-limit=64",
			"--mount", "type=bind,source="+workspace+",target="+workspace, before.Image, "sleep", "infinity"))

		c.inspectSubject("effects-"+mode+"-setup-before", subject)
		setup := []string{"set-up", "--container-id", subject, "--config", config, "--docker-path", "podman"}
		_, stderr, runErr := c.Command(labtest.Context(), "effects-"+mode+"-setup", program, setup...)

		labtest.Must(t, runErr)
		c.noRoutineReuse(stderr)
		created := c.Run("effects-"+mode+"-setup-create-write", "podman", "exec", subject, "cat", "/tmp/explicit-create")
		started := c.Run("effects-"+mode+"-setup-start-write", "podman", "exec", subject, "cat", "/tmp/explicit-start")

		c.Contains(created, "created\n")
		c.Contains(started, "started\n")
		lifecycle := append([]string{"run-user-commands"}, args...)
		lifecycle = append(lifecycle, "--container-id", subject)
		_, stderr, runErr = c.Command(labtest.Context(), "effects-"+mode+"-lifecycle", program, lifecycle...)

		labtest.Must(t, runErr)
		c.noRoutineReuse(stderr)
		createdAfter := c.Run("effects-"+mode+"-create-write", "podman", "exec", subject, "cat", "/tmp/explicit-create")
		startedAfter := c.Run("effects-"+mode+"-start-write", "podman", "exec", subject, "cat", "/tmp/explicit-start")

		c.Equal(createdAfter, created)
		c.Equal(strings.HasPrefix(startedAfter, started), true)
		c.Equal(len(startedAfter) > len(started), true)
		effects = append(effects, []string{created, started, createdAfter, startedAfter})
	}

	c.Equal(effects[0], effects[1])
	c.Equal(c.inspectSubject("effects-final", id).Image, before.Image)
	c.Equal(c.Run("effects-final-installed", "podman", "exec", id, "cat", "/usr/local/share/native-feature-markers"), installed)
}

func (c *campaign) noRoutineReuse(diagnostics string) {
	c.Equal(strings.Contains(diagnostics, "Warning: using existing container"), false)
	c.Equal(strings.Contains(diagnostics, "could not establish"), false)
	c.Equal(strings.Contains(diagnostics, "Select project configuration"), false)
}
