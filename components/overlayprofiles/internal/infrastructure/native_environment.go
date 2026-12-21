package infrastructure

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/jonathan-tyler/devcorator/components/overlayprofiles/internal/core"
)

// NativeEnvironment accesses directory sources, the installed CLI and the rootless engine.
type NativeEnvironment struct {
	Diagnostics io.Writer
	Output      io.Writer
	Engine      string

	freshLabel        string
	freshEngine       string
	watchStartupStops bool

	replayEngine string
	replaySince  string
}

var _ core.Sources = NativeEnvironment{}
var _ core.Runtime = NativeEnvironment{}
var _ core.InstalledCLI = NativeEnvironment{}

func (native NativeEnvironment) Version(ctx context.Context) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	command := exec.CommandContext(ctx, "devcontainer", "--version")
	command.Stderr = native.Diagnostics
	output, err := command.Output()
	observed := strings.TrimSpace(string(output))

	if err != nil {
		return observed, fmt.Errorf("unavailable or unreadable version: %w", err)
	}

	return observed, nil
}

func (native NativeEnvironment) Select(request core.ApplyRequest) (core.Selection, error) {
	folders := []*string{&request.WorkspaceFolder}

	if request.OverlayProfileFolder != "" {
		folders = append(folders, &request.OverlayProfileFolder)
	}

	for _, folder := range folders {
		if *folder == "" {
			return core.Selection{}, fmt.Errorf("--workspace-folder and --overlay directory arguments are required")
		}

		absolute, err := filepath.Abs(*folder)

		if err != nil {
			return core.Selection{}, err
		}

		canonical, err := filepath.EvalSymlinks(absolute)

		if err != nil {
			return core.Selection{}, fmt.Errorf("open directory %s: %w", absolute, err)
		}

		info, err := os.Stat(canonical)

		if err != nil || !info.IsDir() {
			return core.Selection{}, fmt.Errorf("expected readable directory: %s", canonical)
		}

		*folder = canonical
	}

	for _, config := range []*string{&request.Config, &request.OverrideConfig} {
		if *config == "" {
			continue
		}

		absolute, err := filepath.Abs(*config)

		if err != nil {
			return core.Selection{}, err
		}

		*config = absolute
	}

	profile := map[string]json.RawMessage{"features": json.RawMessage(`{}`)}
	var err error

	if request.OverlayProfileFolder != "" {
		profile, err = readObject(filepath.Join(request.OverlayProfileFolder, "devcontainer.json"))
	}

	return core.Selection{Request: request, OverlayProfile: profile}, err
}

func (native NativeEnvironment) command(ctx context.Context, program string, args ...string) ([]byte, error) {
	if program == "podman" && native.Engine != "" {
		program = native.Engine
	}

	command := exec.CommandContext(ctx, program, args...)
	command.Stderr = native.Diagnostics
	command.Stdin = os.Stdin
	command.Env = append(os.Environ(), "DEVCORATOR_DOCKER_PATH="+native.enginePath())

	if native.replaySince != "" {
		command.Env = append(command.Env, "DEVCORATOR_START_EVENT_ENGINE="+native.replayEngine,
			"DEVCORATOR_START_EVENT_SINCE="+native.replaySince)
	}

	var output bytes.Buffer
	command.Stdout = &output

	if native.Output != nil && program == "devcontainer" && len(args) > 0 && args[0] == "up" {
		command.Stdout = io.MultiWriter(&output, native.Output)
	}

	if native.freshLabel != "" {
		command.Env = append(command.Env, "DEVCORATOR_RUN_LABEL="+native.freshLabel,
			"DEVCORATOR_RUN_ENGINE="+native.freshEngine)

		// Startup may spawn provider processes. Terminate the startup group before
		// lifecycle reconciles any container that the engine has already allocated.
		command.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		command.Cancel = func() error { return syscall.Kill(-command.Process.Pid, syscall.SIGTERM) }
		command.WaitDelay = 3 * time.Second

		var phase string

		if native.watchStartupStops && program == "devcontainer" && len(args) != 0 {
			switch args[0] {
			case "up":
				phase = "devcontainer up"
			case "run-user-commands":
				phase = "devcontainer run-user-commands"
			}
		}

		if err := runStartupCommand(command, phase); err != nil {
			return output.Bytes(), fmt.Errorf("%s failed: %w (see diagnostics)", program, err)
		}

		return output.Bytes(), nil
	}

	signals := make(chan os.Signal, 2)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(signals)

	if err := command.Start(); err != nil {
		return nil, err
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

	err := command.Wait()

	if err != nil {
		return output.Bytes(), fmt.Errorf("%s failed: %w (see diagnostics)", program, err)
	}

	return output.Bytes(), nil
}

func (native NativeEnvironment) enginePath() string {
	if native.Engine != "" {
		return native.Engine
	}

	return "podman"
}

func (native NativeEnvironment) Verify(ctx context.Context, request core.ApplyRequest) error {
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" || os.Geteuid() == 0 {
		return fmt.Errorf("up supports nonroot Linux/WSL linux/amd64 with rootless Podman")
	}

	for _, facility := range []string{native.enginePath()} {
		if _, err := exec.LookPath(facility); err != nil {
			return fmt.Errorf("install %s on PATH for native up: %w", facility, err)
		}
	}

	output, err := native.command(ctx, "podman", "info", "--format", "{{.Host.Security.Rootless}} {{.Host.Arch}}")

	if err != nil || strings.TrimSpace(string(output)) != "true amd64" {
		return fmt.Errorf("up requires an accessible rootless linux/amd64 Podman engine: %v", err)
	}

	if request.AuthSecret != "" {
		if strings.ContainsAny(request.AuthSecret, ",=/\n\r") || strings.HasPrefix(request.AuthSecret, "-") {
			return fmt.Errorf("auth secret must name an existing Podman secret, not a path or value")
		}

		if _, err := native.command(ctx, "podman", "secret", "inspect", request.AuthSecret); err != nil {
			return fmt.Errorf("cannot access named Podman auth secret %q; provision it before up: %w", request.AuthSecret, err)
		}
	}

	return nil
}

func labels(request core.ApplyRequest) []string {
	result := []string{"devcontainer.local_folder=" + request.WorkspaceFolder, "devcorator.overlay_profile_folder=" + request.OverlayProfileFolder}

	if request.Config != "" {
		result = append(result, "devcorator.source-config="+request.Config)
	}

	return result
}

func (native NativeEnvironment) Find(ctx context.Context, request core.ApplyRequest) (core.Existing, error) {
	args := []string{"ps", "-aq", "--no-trunc"}
	identity := request
	identity.Config = ""

	for _, label := range labels(identity) {
		args = append(args, "--filter", "label="+label)
	}

	output, err := native.command(ctx, "podman", args...)

	if err != nil {
		return core.Existing{}, err
	}

	ids := strings.Fields(string(output))

	if len(ids) == 0 {
		return core.Existing{}, nil
	}

	var selected core.Existing

	for _, id := range ids {
		output, err = native.command(ctx, "podman", "inspect", "--format", "{{json .Config.Labels}}", id)

		if err != nil {
			return core.Existing{}, err
		}

		var values map[string]string

		if err := json.Unmarshal(output, &values); err != nil {
			return core.Existing{}, fmt.Errorf("inspect environment labels: %w", err)
		}

		if request.Config != "" {
			if values["devcorator.source-config"] == "" {
				return core.Existing{}, fmt.Errorf("existing environment %s lacks source-config identity; refusing implicit adoption or replacement", id)
			}

			if values["devcorator.source-config"] != request.Config {
				continue
			}
		}

		if selected.ContainerID != "" {
			return core.Existing{}, fmt.Errorf("multiple environments match workspace/overlay-profile/config; refusing ambiguous reuse")
		}

		effective := core.Effective{Workspace: values["devcorator.effective"], Config: values["devcorator.effective-config"]}

		if effective.Workspace == "" || effective.Config == "" {
			return core.Existing{}, fmt.Errorf("matching container lacks effective state; refusing replacement")
		}

		selected = core.Existing{ContainerID: id, AuthSecret: values["devcorator.auth-secret"], Effective: effective}
	}

	return selected, nil
}

func (native NativeEnvironment) Start(ctx context.Context, request core.ApplyRequest, effective core.Effective) (string, error) {
	args := []string{"up", "--workspace-folder", effective.Workspace, "--config", effective.Config,
		"--docker-path", filepath.Join(effective.Workspace, "podman-provider"), "--docker-compose-path", "/usr/bin/false"}

	if request.DockerComposePath != "" {
		args[8] = request.DockerComposePath
	}

	// The staged workspace is temporary; preserve explicit native mount behavior.
	args = append(args, stagedWorkspaceOptions(request.Arguments)...)

	additional, readErr := os.ReadFile(filepath.Join(effective.Workspace, "additional-features.json"))

	if readErr == nil {
		args = append(args, "--additional-features", string(additional))
	} else if !os.IsNotExist(readErr) {
		return "", readErr
	}

	for _, label := range labels(request) {
		args = append(args, "--id-label", label)
	}

	if request.AuthSecret != "" {
		args = append(args, "--skip-post-create")
	}

	args = append(args, request.Arguments...)
	return native.start(ctx, request, effective, args)
}

func (native NativeEnvironment) start(ctx context.Context, request core.ApplyRequest, effective core.Effective, args []string) (string, error) {
	runner := native

	if request.AuthSecret != "" {
		// Publish readiness only after the protected account and deferred lifecycle are ready.
		runner.Output = nil
	}

	output, err := runner.up(ctx, request.PodmanStartEventReplay, args)

	if err != nil {
		if request.AuthSecret != "" && native.Output != nil {
			_, _ = native.Output.Write(output)
		}

		return "", core.DelegatedFailure{Err: fmt.Errorf("overlay profile up did not complete; effective state retained at %s: %w", effective.Workspace, err)}
	}

	var result struct {
		Outcome     string `json:"outcome"`
		ContainerID string `json:"containerId"`
	}

	if err := json.Unmarshal(output, &result); err != nil || result.Outcome != "success" || result.ContainerID == "" {
		return "", fmt.Errorf("Dev Container CLI did not report a successful environment identity")
	}

	if request.AuthSecret != "" {
		metadata, err := os.ReadFile(filepath.Join(effective.Workspace, "auth-account.json"))

		if err != nil {
			return "", fmt.Errorf("read effective auth account: %w", err)
		}

		var account authAccount

		if err := json.Unmarshal(metadata, &account); err != nil {
			return "", fmt.Errorf("read effective auth account: %w", err)
		}

		// Podman creates absent secret parents as root. Prepare the supported user's data subtree.
		prepare := []string{"exec", "--user", "0", result.ContainerID, "install", "-d", "-m", "0700", "-o", account.UID, "-g", account.GID}
		prepare = append(prepare, account.Directories...)

		if _, err := native.command(ctx, "podman", prepare...); err != nil {
			return "", fmt.Errorf("prepare runtime auth directory before lifecycle hooks: %w", err)
		}

		commands, err := native.command(ctx, "devcontainer", "run-user-commands", "--workspace-folder", effective.Workspace,
			"--config", effective.Config, "--container-id", result.ContainerID, "--docker-path",
			filepath.Join(effective.Workspace, "podman-provider"), "--docker-compose-path", "/usr/bin/false")

		if err != nil {
			return "", core.DelegatedFailure{Err: fmt.Errorf("overlay profile lifecycle did not complete: %w", err)}
		}

		var lifecycle struct {
			Outcome string `json:"outcome"`
		}

		if json.Unmarshal(commands, &lifecycle) != nil || lifecycle.Outcome != "success" {
			return "", fmt.Errorf("Dev Container CLI did not report successful lifecycle readiness")
		}

		if native.Output != nil {
			if _, err := native.Output.Write(output); err != nil {
				return "", err
			}
		}
	}

	return result.ContainerID, nil
}
