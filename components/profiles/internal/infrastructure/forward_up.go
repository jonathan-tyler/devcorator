package infrastructure

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"time"

	"github.com/jonathan-tyler/devcorator/components/profiles/internal/core"
)

type observedContainer struct {
	ID     string `json:"Id"`
	Config struct{ Labels map[string]string }
	State  struct{ Status string }
}

type upSnapshot struct {
	containers map[string]observedContainer
	complete   bool
}

// Observe the whole ID inventory: an unrelated container is not evidence of reuse, and
// a failed or partial observation is not evidence of absence. Never expose engine diagnostics.
func (native NativeEnvironment) snapshot(ctx context.Context) upSnapshot {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	native.Diagnostics, native.Output = io.Discard, nil
	result := upSnapshot{containers: map[string]observedContainer{}}
	output, err := native.command(ctx, "podman", "ps", "-aq", "--no-trunc")

	if err != nil {
		return result
	}

	ids := strings.Fields(string(output))

	if len(ids) == 0 {
		result.complete = true
		return result
	}

	containers, err := native.inspect(ctx, ids...)

	if err != nil || len(containers) != len(ids) {
		return result
	}

	for index, container := range containers {
		if container.ID != ids[index] {
			return result
		}

		result.containers[container.ID] = container
	}

	result.complete = true
	return result
}

func (native NativeEnvironment) inspect(ctx context.Context, ids ...string) ([]observedContainer, error) {
	output, err := native.command(ctx, "podman", append([]string{"inspect"}, ids...)...)
	var containers []observedContainer

	if err != nil {
		return nil, err
	}

	err = json.Unmarshal(output, &containers)
	return containers, err
}

func nativeOption(args []string, name string) string {
	for index, argument := range args {
		if argument == "--" {
			break
		}

		key, value, inline := strings.Cut(argument, "=")

		if key == name {
			if inline {
				return value
			}

			if index+1 < len(args) {
				return args[index+1]
			}
		}
	}

	return ""
}

func upLabels(request core.ApplyRequest, config string) map[string]string {
	labels := map[string]string{}

	for index := 0; index < len(request.Arguments); index++ {
		if request.Arguments[index] == "--" {
			break
		}

		key, value, inline := strings.Cut(request.Arguments[index], "=")

		if key != "--id-label" {
			continue
		}

		if !inline && index+1 < len(request.Arguments) {
			index++
			value = request.Arguments[index]
		}

		name, value, valid := strings.Cut(value, "=")

		if valid {
			if previous, exists := labels[name]; exists && previous != value {
				return nil
			}

			labels[name] = value
		}
	}

	if len(labels) == 0 {
		if config == "" {
			return nil
		}

		labels["devcontainer.local_folder"] = request.WorkspaceFolder
		labels["devcontainer.config_file"] = config
	}

	return labels
}

func matchesUp(container observedContainer, labels map[string]string, legacy bool) bool {
	if len(labels) == 0 || container.State.Status == "removing" {
		return false
	}

	for key, value := range labels {
		if legacy && key == "devcontainer.config_file" && container.Config.Labels[key] == "" {
			continue
		}

		if actual, present := container.Config.Labels[key]; !present || actual != value {
			return false
		}
	}

	return true
}

func (native NativeEnvironment) correlate(ctx context.Context, before upSnapshot, id string, labels map[string]string, legacy bool) core.NativeUpResult {
	result := core.NativeUpResult{ContainerID: id, Reuse: "unknown"}

	if id == "" || !before.complete {
		return result
	}

	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	native.Diagnostics, native.Output = io.Discard, nil
	containers, err := native.inspect(ctx, id)

	if err != nil || len(containers) != 1 || containers[0].ID != id || !matchesUp(containers[0], labels, legacy) {
		return result
	}

	previous, existed := before.containers[id]

	if !existed {
		result.Reuse = "fresh"
	} else if matchesUp(previous, labels, legacy) {
		for key := range labels {
			if previous.Config.Labels[key] != containers[0].Config.Labels[key] {
				return result
			}
		}

		result.Reuse = "reused"
	}

	return result
}

// ForwardUp preserves native lookup labels while keeping local Features in their
// disposable definition. Observation is advisory, not an atomic uniqueness guarantee.
func (native NativeEnvironment) ForwardUp(ctx context.Context, request core.ApplyRequest) (core.NativeUpResult, error) {
	unknown := core.NativeUpResult{Reuse: "unknown"}
	before := native.snapshot(ctx)
	workspace, err := filepath.Abs(request.WorkspaceFolder)

	if err != nil {
		return unknown, err
	}

	request.WorkspaceFolder = workspace
	config := nativeOption(request.Arguments, "--config")

	if config == "" {
		config, _ = projectConfig(workspace)

		if request.Config != "" && nativeOption(request.Arguments, "--override-config") == "" {
			config = request.Config
		}

		if config == "" && nativeOption(request.Arguments, "--override-config") != "" {
			config = filepath.Join(workspace, ".devcontainer", "devcontainer.json")
		}
	}

	if config != "" {
		config, _ = filepath.Abs(config)
	}

	labels := upLabels(request, config)
	legacy := nativeOption(request.Arguments, "--id-label") == ""
	args := append([]string{"up"}, request.Arguments...)
	overlay := request.ProfileFolder != "" || len(request.AdditionalInputs) > 0 || request.AuthSecret != ""

	if overlay {
		selection, err := native.Select(request)

		if err != nil {
			return unknown, err
		}

		if err := core.ValidateProfile(selection.Profile); err != nil {
			return unknown, err
		}

		if err := native.Verify(ctx, selection.Request); err != nil {
			return unknown, err
		}

		// Reject contradictory metadata only when one subject is established. Missing
		// wrapper metadata is not a conflict and duplicate selection remains native.
		var candidates []observedContainer

		for _, container := range before.containers {
			if matchesUp(container, labels, legacy) {
				candidates = append(candidates, container)
			}
		}

		if before.complete && len(candidates) == 1 && !requestsReplacement(request.Arguments) {
			metadata := candidates[0].Config.Labels

			if source := metadata["devcorator.source-config"]; legacy && source != "" && source != config {
				return unknown, fmt.Errorf("existing environment has conflicting source-config identity; refusing implicit adoption or replacement")
			}

			if binding, known := metadata["devcorator.auth-secret"]; known && binding != request.AuthSecret {
				return unknown, fmt.Errorf("existing environment has a different auth-secret binding; reuse is not an update")
			}
		}

		effective, err := native.PrepareDefinition(ctx, selection)

		if err != nil {
			return unknown, err
		}

		// Local Feature containment requires the effective workspace/config. Explicit
		// native labels carry the original identity, never the temporary paths/profile.
		args = []string{"up", "--workspace-folder", effective.Workspace, "--config", effective.Config,
			"--docker-path", filepath.Join(effective.Workspace, "podman-provider"), "--docker-compose-path", request.DockerComposePath}

		if legacy {
			identity, err := native.inferredLabels(ctx, workspace, config, requestsReplacement(request.Arguments))

			if err != nil {
				return unknown, err
			}

			for _, label := range identity {
				args = append(args, "--id-label", label)
			}
		}

		for _, option := range []string{"--buildkit=never", "--mount-workspace-git-root=false"} {
			key, _, _ := strings.Cut(option, "=")
			explicit := false

			for _, argument := range request.Arguments {
				name, _, _ := strings.Cut(argument, "=")

				if name == key || name == "--no-"+strings.TrimPrefix(key, "--") {
					explicit = true
				}
			}

			if !explicit {
				args = append(args, option)
			}
		}

		for index := 0; index < len(request.Arguments); index++ {
			if request.Arguments[index] == "--" {
				args = append(args, request.Arguments[index:]...)
				break
			}

			key, _, inline := strings.Cut(request.Arguments[index], "=")

			switch key {
			case "--workspace-folder", "--config", "--override-config", "--docker-path", "--docker-compose-path":
				if !inline {
					index++
				}
			default:
				args = append(args, request.Arguments[index])
			}
		}

		if request.AuthSecret != "" {
			args = append(args, "--skip-post-create")
			id, err := native.start(ctx, request, effective, args)
			return native.correlate(ctx, before, id, labels, legacy), err
		}

		output, err := native.command(ctx, "devcontainer", args...)

		if err != nil {
			return unknown, core.DelegatedFailure{Err: err}
		}

		return native.correlate(ctx, before, successfulUpID(output), labels, legacy), nil
	}

	// Provider defaults are inserted before user arguments without rewriting explicit values.
	defaults := []string{"up"}

	if nativeOption(request.Arguments, "--docker-path") == "" {
		defaults = append(defaults, "--docker-path", request.DockerPath)
	}

	if nativeOption(request.Arguments, "--docker-compose-path") == "" {
		defaults = append(defaults, "--docker-compose-path", request.DockerComposePath)
	}

	args = append(defaults, args[1:]...)
	output, err := native.command(ctx, "devcontainer", args...)

	if err != nil {
		return unknown, core.DelegatedFailure{Err: err}
	}

	return native.correlate(ctx, before, successfulUpID(output), labels, legacy), nil
}

func requestsReplacement(args []string) bool {
	replace := false
	count := 0

	for index, argument := range args {
		if argument == "--" {
			break
		}

		if strings.HasPrefix(argument, "--remove-existing-container") || argument == "--no-remove-existing-container" {
			count++
		}

		if argument == "--remove-existing-container=true" {
			replace = true
		}

		if argument == "--remove-existing-container" {
			replace = index+1 == len(args) || args[index+1] != "false"
		}
	}

	return replace && count == 1
}

func successfulUpID(output []byte) string {
	var result struct{ Outcome, ContainerID string }

	if json.Unmarshal(output, &result) != nil || result.Outcome != "success" {
		return ""
	}

	return result.ContainerID
}

// Match the admitted Linux CLI's findContainerAndIdLabels order, including its
// first-result legacy test. Native up still chooses among duplicates itself.
func (native NativeEnvironment) inferredLabels(ctx context.Context, workspace, config string, replace bool) ([]string, error) {
	old := []string{"devcontainer.local_folder=" + workspace}
	current := append(append([]string{}, old...), "devcontainer.config_file="+config)
	find := func(labels []string) (observedContainer, error) {
		args := []string{"ps", "-q", "-a"}

		for _, label := range labels {
			args = append(args, "--filter", "label="+label)
		}

		output, err := native.command(ctx, "podman", args...)

		if err != nil {
			return observedContainer{}, err
		}

		ids := strings.Fields(string(output))

		if len(ids) == 0 {
			return observedContainer{}, nil
		}

		containers, err := native.inspect(ctx, ids...)

		if err != nil {
			return observedContainer{}, err
		}

		for _, container := range containers {
			if container.State.Status != "removing" {
				return container, nil
			}
		}

		return observedContainer{}, nil
	}

	existing, err := find(current)

	if err != nil || existing.ID != "" {
		return current, err
	}

	existing, err = find(old)

	if err != nil {
		return nil, err
	}

	if existing.ID != "" && existing.Config.Labels["devcontainer.config_file"] == "" {
		if replace {
			if _, err := native.command(ctx, "podman", "rm", "-f", existing.ID); err != nil {
				return nil, err
			}
		} else {
			return old, nil
		}
	}

	return current, nil
}
