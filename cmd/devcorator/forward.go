package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/jonathan-tyler/devcorator/components/overlayprofiles"
)

type invocation struct {
	args                 []string
	overlayProfileFolder string
	additional           []string
	workspace            string
	config               string
	override             string
	engine               string
	compose              string
	help                 bool
	buildPath            int
	workspaceExplicit    bool
	pick                 bool
	engineExplicit       bool
	composeExplicit      bool
}

func supportsFeatures(command string) bool {
	return command == "up" || command == "build" || command == "read-configuration"
}

func usesRuntime(command string) bool {
	switch command {
	case "up", "build", "exec", "read-configuration", "set-up", "run-user-commands", "upgrade":
		return true
	default:
		return false
	}
}

// Inspect only native option positions. In particular, exec's command and its tail are opaque.
func parseInvocation(args []string) (invocation, error) {
	result := invocation{args: []string{args[0]}, workspace: ".", buildPath: -1}
	command := args[0]

	for index := 1; index < len(args); index++ {
		argument := args[index]

		if argument == "--" || (command == "exec" && !strings.HasPrefix(argument, "-")) {
			result.args = append(result.args, args[index:]...)
			break
		}

		key, value, inline := strings.Cut(argument, "=")
		end := nativeOptionEnd(command, args, index)

		if key == "--pick" {
			if !supportsFeatures(command) {
				return result, fmt.Errorf("--pick is supported only on up, build and read-configuration")
			}

			if inline {
				return result, fmt.Errorf("--pick does not take a value")
			}

			result.pick = true
			continue
		}

		if key == "--help" || key == "-h" {
			result.help = !inline || value == "true"

			if !inline && end == index+2 && args[index+1] == "false" {
				result.help = false
			}
		}

		if key == "--auth-secret" && usesRuntime(command) {
			return result, fmt.Errorf("flag provided but not defined: -auth-secret")
		}

		owned := (supportsFeatures(command) && (key == "--overlay" || key == "--additional-features"))
		observed := (usesRuntime(command) || command == "outdated") && (key == "--workspace-folder" || key == "--config" || key == "--override-config" || key == "--docker-path" || key == "--docker-compose-path")

		if owned || observed {
			if !inline {
				if owned && index+1 == len(args) {
					return result, fmt.Errorf("%s requires a value", key)
				}

				if owned {
					end = index + 2
				}

				if end == index+2 {
					value = args[index+1]
				}
			}

			if owned && !validPath(value) {
				return result, fmt.Errorf("%s requires a nonempty value", key)
			}

			// Native subprocesses may change cwd before invoking these executables.
			if (key == "--docker-path" || key == "--docker-compose-path") &&
				!filepath.IsAbs(value) && strings.ContainsRune(value, filepath.Separator) {
				absolute, err := filepath.Abs(value)

				if err != nil {
					return result, err
				}

				value = absolute

				if inline {
					argument = key + "=" + value
				}
			}

			switch key {
			case "--overlay":
				result.overlayProfileFolder = value
			case "--additional-features":
				result.additional = append(result.additional, value)
			case "--workspace-folder":
				result.workspace = value
				result.workspaceExplicit = true
			case "--config":
				result.config = value
			case "--override-config":
				result.override = value
			case "--docker-path":
				result.engine = value
				result.engineExplicit = true
			case "--docker-compose-path":
				result.compose = value
				result.composeExplicit = true
			}

			if !owned {
				if inline {
					result.args = append(result.args, argument)
				} else if end == index+2 {
					result.args = append(result.args, argument, value)
				} else {
					result.args = append(result.args, argument)
				}
			}

			index = end - 1
			continue
		}

		result.args = append(result.args, argument)

		if command == "build" && !strings.HasPrefix(argument, "-") && result.buildPath < 0 {
			if !result.workspaceExplicit {
				result.workspace = argument
			}

			result.buildPath = len(result.args) - 1
		}

		result.args = append(result.args, args[index+1:end]...)
		index = end - 1
	}

	return result, nil
}

func forward(args []string, stdout, stderr io.Writer) int {
	invocation, err := parseInvocation(args)

	if err != nil {
		fmt.Fprintf(stderr, "devcorator: %v\n", err)
		return 2
	}

	if invocation.help {
		wrapperOptions := ""

		if supportsFeatures(args[0]) {
			wrapperOptions = " [--pick] [--overlay DIR]"
		}

		fmt.Fprintf(stdout, "Usage: devcorator %s%s [native options]\nUse the installed devcontainer %s --help for detailed native options.\n", args[0], wrapperOptions, args[0])
		return 0
	}

	if invocation.pick {
		if err := requirePickerTerminal(); err != nil {
			return reportProcessError(err, stderr)
		}
	}

	settings, err := readSettings()

	if err != nil {
		return reportProcessError(err, stderr)
	}

	explicitEngine, explicitCompose := invocation.engineExplicit, invocation.composeExplicit

	if !explicitEngine {
		invocation.engine = settings.DockerPath
	}

	if !explicitCompose {
		invocation.compose = settings.DockerComposePath
	}

	ctx := overlayprofiles.WithCLIAdmission(context.Background())

	if err := overlayprofiles.AdmitInstalledCLI(ctx, stderr); err != nil {
		fmt.Fprintf(stderr, "devcorator: %v\n", err)
		return 1
	}

	if supportsFeatures(args[0]) {
		if err := selectProject(&invocation, stderr); err != nil {
			return reportProcessError(err, stderr)
		}

		if err := selectOverlayProfile(&invocation, settings.OverlayProfilesDirectory, stderr); err != nil {
			return reportProcessError(err, stderr)
		}
	}

	additional := ""
	releaseFeatures := func() {}

	if args[0] != "up" && (invocation.overlayProfileFolder != "" || len(invocation.additional) > 0) {
		var effective overlayprofiles.OverlayProfilesDefinition
		effective, additional, releaseFeatures, err = overlayprofiles.PrepareCommand(ctx, overlayprofiles.OverlayProfilesApplyRequest{
			WorkspaceFolder: invocation.workspace, OverlayProfileFolder: invocation.overlayProfileFolder, Config: invocation.config, OverrideConfig: invocation.override,
			AdditionalInputs: invocation.additional, Arguments: invocation.args[1:],
		}, featureDiagnostics{stderr})

		if err != nil {
			return reportProcessError(err, stderr)
		}

		if invocation.buildPath >= 0 {
			invocation.args = append(invocation.args[:invocation.buildPath], invocation.args[invocation.buildPath+1:]...)
		}

		invocation.args = append([]string{args[0], "--workspace-folder", effective.Workspace, "--config", effective.Config}, overlayArguments(args[0], invocation.args[1:])...)
		explicitEngine, explicitCompose = false, false
	}

	defer releaseFeatures()

	if args[0] == "up" {
		request := overlayprofiles.OverlayProfilesApplyRequest{
			WorkspaceFolder: invocation.workspace, OverlayProfileFolder: invocation.overlayProfileFolder, Config: invocation.config, OverrideConfig: invocation.override,
			AuthSecret: settings.AuthSecret, DockerPath: invocation.engine, DockerComposePath: invocation.compose,
			PodmanStartEventReplay: settings.PodmanStartEventReplay && !invocation.engineExplicit && invocation.engine == "podman",
			AdditionalInputs:       invocation.additional, Arguments: invocation.args[1:],
		}

		result, err := overlayprofiles.ApplyNative(ctx, request, stdout, featureDiagnostics{stderr})
		var delegated overlayprofiles.DelegatedFailure

		if err != nil && !errors.As(err, &delegated) {
			fmt.Fprintf(stderr, "devcorator: %v\n", err)
			return 1
		}

		if err == nil {
			switch result.Reuse {
			case "reused":
				fmt.Fprintf(featureDiagnostics{stderr}, "Warning: using existing container %s; the selected overlay profile's Features are not installed anew, runtime mounts are not updated and installed customization may differ.\n", result.ContainerID)
			case "unknown":
				fmt.Fprintln(featureDiagnostics{stderr}, "Warning: could not establish whether native up created or reused the returned container; do not assume the selected overlay profile's Features were installed anew or runtime mounts were applied.")
			}
		}

		return reportProcessError(err, stderr)
	}

	forwarded := invocation.args

	if usesRuntime(args[0]) {
		// Insert defaults before an exec separator or child, never at the end of its argv.
		defaults := []string{args[0]}

		if !explicitEngine {
			defaults = append(defaults, "--docker-path", invocation.engine)
		}

		if !explicitCompose && args[0] != "set-up" {
			defaults = append(defaults, "--docker-compose-path", invocation.compose)
		}

		forwarded = append(defaults, forwarded[1:]...)
	}

	if additional != "" {
		options := []string{"--additional-features", additional}

		boundary := len(forwarded)

		for index := 1; index < len(forwarded); index = nativeOptionEnd(args[0], forwarded, index) {
			if forwarded[index] == "--" {
				boundary = index
				break
			}
		}

		withOptions := append([]string{}, forwarded[:boundary]...)
		withOptions = append(withOptions, options...)
		forwarded = append(withOptions, forwarded[boundary:]...)
	}

	return delegate(forwarded, stdout, stderr)
}

type featureDiagnostics struct {
	io.Writer
}

func (diagnostics featureDiagnostics) Write(data []byte) (int, error) {
	file, isFile := diagnostics.Writer.(*os.File)
	_, noColor := os.LookupEnv("NO_COLOR")

	if isFile && !noColor && os.Getenv("TERM") != "" && os.Getenv("TERM") != "dumb" && strings.HasPrefix(string(data), "Warning:") {
		info, err := file.Stat()

		if err == nil && info.Mode()&os.ModeCharDevice != 0 {
			_, err := fmt.Fprintf(file, "\x1b[33m%s\x1b[0m", data)
			return len(data), err
		}
	}

	return diagnostics.Writer.Write(data)
}

func overlayArguments(command string, args []string) []string {
	var result []string

	for index := 0; index < len(args); {
		if args[index] == "--" {
			return append(result, args[index:]...)
		}

		key, _, _ := strings.Cut(args[index], "=")
		end := nativeOptionEnd(command, args, index)

		switch key {
		case "--workspace-folder", "--config", "--override-config", "--docker-path", "--docker-compose-path":
		default:
			result = append(result, args[index:end]...)
		}

		index = end
	}

	return result
}

func delegate(args []string, stdout, stderr io.Writer) int {
	command := exec.Command("devcontainer", args...)
	command.Stdin, command.Stdout, command.Stderr = os.Stdin, stdout, stderr
	signals := make(chan os.Signal, 2)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(signals)

	if err := command.Start(); err != nil {
		return reportProcessError(err, stderr)
	}

	done := make(chan struct{})
	defer close(done)

	go func() {
		for {
			select {
			case received := <-signals:
				_ = command.Process.Signal(received)
			case <-done:
				return
			}
		}
	}()

	return reportProcessError(command.Wait(), stderr)
}

func reportProcessError(err error, stderr io.Writer) int {
	if err == nil {
		return 0
	}

	var exit *exec.ExitError

	if errors.As(err, &exit) {
		if wait, ok := exit.Sys().(syscall.WaitStatus); ok && wait.Signaled() {
			return -int(wait.Signal())
		}

		return exit.ExitCode()
	}

	fmt.Fprintf(stderr, "devcorator: %v\n", err)
	return 1
}
