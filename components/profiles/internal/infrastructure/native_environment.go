package infrastructure

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/jonathan-tyler/devcorator/components/profiles/internal/core"
)

// NativeEnvironment accesses directory sources, the installed CLI and the rootless engine.
type NativeEnvironment struct {
	Diagnostics io.Writer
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
	for _, folder := range []*string{&request.WorkspaceFolder, &request.ProfileFolder} {
		if *folder == "" {
			return core.Selection{}, fmt.Errorf("--workspace-folder and --profile directory arguments are required")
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

	profile, err := readObject(filepath.Join(request.ProfileFolder, "devcontainer.json"))

	return core.Selection{Request: request, Profile: profile}, err
}

func (native NativeEnvironment) command(ctx context.Context, program string, args ...string) ([]byte, error) {
	command := exec.CommandContext(ctx, program, args...)
	command.Stderr = native.Diagnostics
	output, err := command.Output()

	if err != nil {
		return nil, fmt.Errorf("%s failed: %w (see diagnostics)", program, err)
	}

	return output, nil
}

func (native NativeEnvironment) Verify(ctx context.Context, request core.ApplyRequest) error {
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" || os.Geteuid() == 0 {
		return fmt.Errorf("up supports nonroot Linux/WSL linux/amd64 with rootless Podman")
	}

	for _, facility := range []string{"podman"} {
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
	return []string{"devcontainer.local_folder=" + request.WorkspaceFolder, "devcorator.profile=" + request.ProfileFolder}
}

func (native NativeEnvironment) Find(ctx context.Context, request core.ApplyRequest) (core.Existing, error) {
	args := []string{"ps", "-aq", "--no-trunc"}

	for _, label := range labels(request) {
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

	if len(ids) != 1 {
		return core.Existing{}, fmt.Errorf("multiple environments match workspace/profile; refusing ambiguous reuse")
	}

	output, err = native.command(ctx, "podman", "inspect", "--format", "{{json .Config.Labels}}", ids[0])

	if err != nil {
		return core.Existing{}, err
	}

	var values map[string]string

	if err := json.Unmarshal(output, &values); err != nil {
		return core.Existing{}, fmt.Errorf("inspect environment labels: %w", err)
	}

	effective := core.Effective{Workspace: values["devcorator.effective"], Config: values["devcorator.effective-config"]}

	if effective.Workspace == "" || effective.Config == "" {
		return core.Existing{}, fmt.Errorf("matching container lacks effective state; refusing replacement")
	}

	return core.Existing{ContainerID: ids[0], AuthSecret: values["devcorator.auth-secret"], Effective: effective}, nil
}

func (native NativeEnvironment) Start(ctx context.Context, request core.ApplyRequest, effective core.Effective) (string, error) {
	args := []string{"up", "--workspace-folder", effective.Workspace, "--config", effective.Config,
		"--docker-path", filepath.Join(effective.Workspace, "podman-provider"), "--docker-compose-path", "/usr/bin/false",
		"--buildkit=never", "--mount-workspace-git-root=false"}

	for _, label := range labels(request) {
		args = append(args, "--id-label", label)
	}

	if request.AuthSecret != "" {
		args = append(args, "--skip-post-create")
	}

	output, err := native.command(ctx, "devcontainer", args...)

	if err != nil {
		return "", fmt.Errorf("profile up did not complete; effective state retained at %s: %w", effective.Workspace, err)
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
			return "", fmt.Errorf("profile lifecycle did not complete: %w", err)
		}

		var lifecycle struct {
			Outcome string `json:"outcome"`
		}

		if json.Unmarshal(commands, &lifecycle) != nil || lifecycle.Outcome != "success" {
			return "", fmt.Errorf("Dev Container CLI did not report successful lifecycle readiness")
		}
	}

	return result.ContainerID, nil
}
