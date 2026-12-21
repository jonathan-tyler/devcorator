package infrastructure

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/jonathan-tyler/devcorator/components/overlayprofiles/internal/core"
)

//go:embed fresh-provider.sh
var freshProvider []byte

type FreshEnvironment struct {
	ContainerID         string
	ExecOptions         []string
	AllocationAttempted bool
	directories         []string
}

func (environment FreshEnvironment) Release() error {
	var failures []error

	for _, directory := range environment.directories {
		if err := os.RemoveAll(directory); err != nil {
			failures = append(failures, fmt.Errorf("release temporary run definition: %w", err))
		}
	}

	return errors.Join(failures...)
}

func (native NativeEnvironment) LaunchFresh(ctx context.Context, request core.ApplyRequest, label string) (environment FreshEnvironment, launchErr error) {
	if err := native.Verify(ctx, request); err != nil {
		return environment, err
	}

	providerDir, err := os.MkdirTemp("", "devcorator-run-")

	if err != nil {
		return environment, err
	}

	environment.directories = append(environment.directories, providerDir)
	defer func() {
		_, err := os.Stat(filepath.Join(providerDir, "allocation-attempted"))
		environment.AllocationAttempted = err == nil
	}()

	engine := filepath.Join(providerDir, "engine")
	compose := filepath.Join(providerDir, "compose")

	for _, path := range []string{engine, compose} {
		if err := os.WriteFile(path, freshProvider, 0700); err != nil {
			return environment, err
		}
	}

	native.freshLabel, native.freshEngine = label, native.enginePath()
	native.watchStartupStops = request.OverlayProfileFolder != ""

	up := []string{"up", "--id-label", label, "--docker-path", engine, "--docker-compose-path", compose}
	environment.ExecOptions = []string{"--docker-path", request.DockerPath, "--docker-compose-path", request.DockerComposePath}
	customized := request.OverlayProfileFolder != "" || len(request.AdditionalInputs) != 0 || request.AuthSecret != ""

	if customized {
		selection, err := native.Select(request)

		if err != nil {
			return environment, err
		}

		if err := core.ValidateOverlayProfile(selection.OverlayProfile); err != nil {
			return environment, err
		}

		effective, err := native.PrepareDefinition(ctx, selection)

		if err != nil {
			return environment, err
		}

		environment.directories = append(environment.directories, effective.Workspace)
		native.freshEngine = filepath.Join(effective.Workspace, "podman-provider")
		selectors := []string{"--workspace-folder", effective.Workspace, "--config", effective.Config}
		environment.ExecOptions = append(environment.ExecOptions, selectors...)
		up = append(up, selectors...)
		up = append(up, stagedUpOptions(request.Arguments)...)

		if request.AuthSecret != "" {
			up = append(up, "--skip-post-create")
		}

		environment.ContainerID, err = native.start(ctx, request, effective, up)
		return environment, err
	}

	// The invocation label suppresses native default workspace inference. Keep the
	// normal cwd fallback explicit and leave actual config lookup to the CLI.
	if !hasWorkspaceArgument(request.Arguments) {
		up = append(up, "--workspace-folder", request.WorkspaceFolder)
	}

	lockMode, err := freshLockMode(request)

	if err != nil {
		return environment, err
	}

	up = append(up, lockMode)
	up = append(up, withoutSelectors(request.Arguments, false)...)
	environment.ExecOptions = append(environment.ExecOptions, "--workspace-folder", request.WorkspaceFolder)

	if request.Config != "" {
		environment.ExecOptions = append(environment.ExecOptions, "--config", request.Config)
	}

	if request.OverrideConfig != "" {
		environment.ExecOptions = append(environment.ExecOptions, "--override-config", request.OverrideConfig)
	}

	output, err := native.up(ctx, request.PodmanStartEventReplay, up)

	if err != nil {
		return environment, core.DelegatedFailure{Err: err}
	}

	environment.ContainerID = successfulUpID(output)
	return environment, nil
}

func freshLockMode(request core.ApplyRequest) (string, error) {
	// Native up may write source locks by default. Honor a selected lock as
	// frozen; do not generate a source lock when one is absent.
	config, err := sourceConfig(request)

	if err != nil {
		// A missing definition remains native CLI validation.
		return "--no-lockfile", nil
	}

	_, err = os.Stat(projectLockfile(config))

	switch {
	case err == nil:
		return "--frozen-lockfile", nil
	case os.IsNotExist(err):
		return "--no-lockfile", nil
	default:
		return "", fmt.Errorf("select read-only project lockfile policy: %w", err)
	}
}

func hasWorkspaceArgument(args []string) bool {
	for _, argument := range args {
		key, _, _ := strings.Cut(argument, "=")

		if key == "--workspace-folder" {
			return true
		}
	}

	return false
}
