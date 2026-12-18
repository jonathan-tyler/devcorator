package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/jonathan-tyler/devcorator/components/lifecycle"
	"github.com/jonathan-tyler/devcorator/components/overlayprofiles"
)

const freshUsage = `Usage: devcorator run [--rm] [--pick] [--overlay DIR] [native up options] -- COMMAND [ARGS...]

Create a fresh single-container environment, execute COMMAND and stop the container.
--rm removes the stopped container, not volumes or writes to the mounted workspace.
Container identity, replacement and source lockfile writes are not caller-controlled.
`

func parseFreshOptions(args []string) (invocation, bool, []string, error) {
	boundary := slices.Index(args, "--")
	options := args
	var child []string

	if boundary >= 0 {
		options, child = args[:boundary], args[boundary+1:]
	}

	up := []string{"up"}
	remove := false

	for index := 0; index < len(options); {
		argument := options[index]
		key, value, inline := strings.Cut(argument, "=")
		option := nativeLongOption(key)
		end := nativeOptionEnd("up", options, index)

		switch {
		case key == "--rm":
			if inline {
				return invocation{}, false, nil, fmt.Errorf("--rm does not take a value")
			}

			remove = true
			index++
			continue
		case strings.HasPrefix(key, "--"):
			switch option {
			case "id-label", "container-id", "remove-existing-container", "expect-existing-container",
				"no-lockfile", "frozen-lockfile", "experimental-lockfile", "experimental-frozen-lockfile",
				"version":
				return invocation{}, false, nil, fmt.Errorf("%s is not available on run", key)
			case "workspace-folder", "override-config", "docker-path", "docker-compose-path", "additional-features":
				argument = "--" + option

				if inline {
					argument += "=" + value
				}
			}
		}

		up = append(up, argument)
		up = append(up, options[index+1:end]...)
		index = end
	}

	selected, err := parseInvocation(up)

	if err == nil && !selected.help && (len(child) == 0 || child[0] == "") {
		err = fmt.Errorf("run requires -- COMMAND [ARGS...]")
	}

	return selected, remove, child, err
}

func runFresh(args []string, stdout, stderr io.Writer) int {
	selected, remove, child, err := parseFreshOptions(args)

	if err != nil {
		fmt.Fprintf(stderr, "devcorator: %v\n", err)
		return 2
	}

	if selected.help {
		_, err := io.WriteString(stdout, freshUsage)
		return reportProcessError(err, stderr)
	}

	if selected.pick {
		if err := requirePickerTerminal(); err != nil {
			return reportProcessError(err, stderr)
		}
	}

	settings, err := readSettings()

	if err != nil {
		return reportProcessError(err, stderr)
	}

	if !selected.engineExplicit {
		selected.engine = settings.DockerPath
	}

	if !selected.composeExplicit {
		selected.compose = settings.DockerComposePath
	}

	if err := selectProject(&selected, stderr); err != nil {
		return reportProcessError(err, stderr)
	}

	if err := selectOverlayProfile(&selected, settings.OverlayProfilesDirectory, stderr); err != nil {
		return reportProcessError(err, stderr)
	}

	ctx, cancel := context.WithCancelCause(context.Background())
	defer cancel(nil)

	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)
	defer signal.Stop(signals)

	go func() {
		select {
		case received := <-signals:
			cancel(runInterruption(received.(syscall.Signal)))
		case <-ctx.Done():
		}
	}()

	if err := overlayprofiles.AdmitInstalledCLI(ctx, stderr); err != nil {
		return freshExitCode(ctx, err, nil, stderr)
	}

	request := overlayprofiles.OverlayProfilesApplyRequest{
		WorkspaceFolder: selected.workspace, Config: selected.config, OverrideConfig: selected.override,
		OverlayProfileFolder: selected.overlayProfileFolder, AdditionalInputs: selected.additional, AuthSecret: settings.AuthSecret,
		DockerPath: selected.engine, DockerComposePath: selected.compose, Arguments: selected.args[1:],
		PodmanStartEventReplay: settings.PodmanStartEventReplay && !selected.engineExplicit && selected.engine == "podman",
	}

	component := lifecycle.CreateRuntimeLifecycleComponent(selected.engine, stderr)
	var environment overlayprofiles.FreshEnvironment

	err, cleanupErr := component.RunFresh(ctx, remove,
		func(ctx context.Context, label string) (string, bool, error) {
			var launchErr error
			environment, launchErr = overlayprofiles.LaunchFresh(ctx, request, label, featureDiagnostics{stderr})

			// With startup in the foreground, the terminal can signal the
			// native process group instead of Devcorator. Mark that allocation
			// as interrupted before lifecycle reconciliation.
			var exit *exec.ExitError

			if errors.As(launchErr, &exit) {
				if wait, ok := exit.Sys().(syscall.WaitStatus); ok && wait.Signaled() {
					switch wait.Signal() {
					case syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP:
						cancel(runInterruption(wait.Signal()))
					}
				}
			}

			return environment.ContainerID, environment.AllocationAttempted, launchErr
		},
		func(ctx context.Context, id string) error {
			return execFresh(ctx, environment.ExecOptions, id, child, stdout, stderr)
		})

	var missing overlayprofiles.MissingProjectDefinition

	if selected.overlayProfileFolder != "" && errors.As(err, &missing) {
		fmt.Fprintf(stderr, "devcorator: no Dev Container definition found for project workspace %q; choose a project with a Dev Container definition or pass --config FILE\n", missing.Workspace)
	}

	return freshExitCode(ctx, err, errors.Join(cleanupErr, environment.Release()), stderr)
}

type runInterruption syscall.Signal

func (interruption runInterruption) Error() string {
	return syscall.Signal(interruption).String()
}

func freshExitCode(ctx context.Context, err, cleanupErr error, diagnostics io.Writer) int {
	if cleanupErr != nil {
		fmt.Fprintf(diagnostics, "devcorator: run cleanup: %v\n", cleanupErr)
	}

	var interruption runInterruption

	if errors.As(context.Cause(ctx), &interruption) {
		return -int(interruption)
	}

	code := reportProcessError(err, diagnostics)

	if code == 0 && cleanupErr != nil {
		return 1
	}

	return code
}

func execFresh(ctx context.Context, options []string, id string, child []string, stdout, stderr io.Writer) error {
	args := append([]string{"exec", "--container-id", id}, options...)
	args = append(args, "--")
	args = append(args, child...)

	command := exec.CommandContext(ctx, "devcontainer", args...)
	command.Stdin, command.Stdout, command.Stderr = os.Stdin, stdout, stderr
	command.WaitDelay = 3 * time.Second
	command.Cancel = func() error {
		var interruption runInterruption

		if errors.As(context.Cause(ctx), &interruption) {
			return command.Process.Signal(syscall.Signal(interruption))
		}

		return command.Process.Kill()
	}

	return command.Run()
}
