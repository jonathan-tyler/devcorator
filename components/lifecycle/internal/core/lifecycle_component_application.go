package core

import (
	"context"
	"fmt"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
)

// Container is an inspected runtime record, not a name or mount-based identity.
type Container struct {
	ID, Name, State string
	Labels          map[string]string
}

type Target struct {
	ID              string  `json:"id"`
	Name            string  `json:"name"`
	State           string  `json:"state"`
	WorkspaceFolder string  `json:"workspaceFolder"`
	ConfigFile      *string `json:"configFile"`
}

type Selectors struct {
	ContainerID, WorkspaceFolder, ConfigFile string
}

const WorkspaceLabel = "devcontainer.local_folder"

type Runtime interface {
	WorkspaceContainers(context.Context) ([]Container, error)
	RunIDs(context.Context, string) ([]string, error)
	Inspect(context.Context, string) (Container, error)
	Stop(context.Context, string) error
	Remove(context.Context, string) error
}

type LifecycleComponentApplication struct {
	Runtime Runtime
}

func verifiedPath(value string) string {
	if !filepath.IsAbs(value) || strings.ContainsAny(value, "\x00\r\n") {
		return ""
	}

	return filepath.Clean(value)
}

func identify(record Container) (Target, error) {
	target := Target{ID: record.ID, Name: record.Name, State: record.State}
	target.WorkspaceFolder = verifiedPath(record.Labels[WorkspaceLabel])

	if target.ID == "" || strings.HasPrefix(target.ID, "-") || strings.ContainsAny(target.ID, " \t\r\n") || target.WorkspaceFolder == "" {
		return target, fmt.Errorf("container %q lacks verified primary workspace identity", record.ID)
	}

	source := record.Labels["devcorator.source-config"]
	native := record.Labels["devcontainer.config_file"]

	// Wrapped subjects retain original identity separately from disposable native paths.
	if source != "" && native != "" && native != source && native != record.Labels["devcorator.effective-config"] {
		return target, fmt.Errorf("container %s has contradictory config identity", record.ID)
	}

	config := native

	if source != "" {
		config = source
	} else if native == record.Labels["devcorator.effective-config"] || record.Labels["devcorator.overlay_profile_folder"] != "" {
		// An effective config is not evidence of the original source config.
		config = ""
	}

	if config != "" {
		config = verifiedPath(config)

		if config == "" {
			return target, fmt.Errorf("container %s has unverifiable config identity", record.ID)
		}

		target.ConfigFile = &config
	}

	return target, nil
}

func matches(target Target, selectors Selectors) bool {
	return (selectors.ContainerID == "" || selectors.ContainerID == target.ID) &&
		(selectors.WorkspaceFolder == "" || selectors.WorkspaceFolder == target.WorkspaceFolder) &&
		(selectors.ConfigFile == "" || (target.ConfigFile != nil && selectors.ConfigFile == *target.ConfigFile))
}

func eligible(target Target, action string, explicit bool) bool {
	if !explicit && target.ConfigFile == nil {
		return false
	}

	switch action {
	case "exec":
		return target.State == "running"
	case "stop":
		return target.State == "running" || (explicit && stopped(target.State))
	case "down":
		return target.State == "running" || stopped(target.State)
	}

	return false
}

func stopped(state string) bool {
	return state == "exited" || state == "stopped" || state == "created" || state == "configured"
}

func (app LifecycleComponentApplication) List(ctx context.Context, workspace string, all bool) ([]Target, error) {
	return app.inventory(ctx, Selectors{WorkspaceFolder: workspace}, "", all)
}

func (app LifecycleComponentApplication) StopCandidates(ctx context.Context, selectors Selectors) ([]Target, error) {
	return app.candidates(ctx, selectors, "stop")
}

func (app LifecycleComponentApplication) DownCandidates(ctx context.Context, selectors Selectors) ([]Target, error) {
	return app.candidates(ctx, selectors, "down")
}

func (app LifecycleComponentApplication) ExecCandidates(ctx context.Context, selectors Selectors) ([]Target, error) {
	return app.candidates(ctx, selectors, "exec")
}

func (app LifecycleComponentApplication) candidates(ctx context.Context, selectors Selectors, action string) ([]Target, error) {
	targets, err := app.inventory(ctx, selectors, action, true)

	if err != nil {
		return nil, err
	}

	if len(targets) == 0 {
		return nil, fmt.Errorf("no eligible %s target matches all selectors; list --all, then supply a matching --container-id (full ID), --workspace-folder or --config", action)
	}

	return targets, nil
}

func (app LifecycleComponentApplication) inventoryRecords(ctx context.Context, id string) ([]Container, error) {
	if id == "" {
		return app.Runtime.WorkspaceContainers(ctx)
	}

	record, err := app.Runtime.Inspect(ctx, id)

	if err != nil {
		return nil, err
	}

	if record.ID != id {
		return nil, fmt.Errorf("inspect returned a different ID for %q; supply the exact full container ID", id)
	}

	return []Container{record}, nil
}

func (app LifecycleComponentApplication) inventory(ctx context.Context, selectors Selectors, action string, all bool) ([]Target, error) {
	records, err := app.inventoryRecords(ctx, selectors.ContainerID)

	if err != nil {
		return nil, err
	}

	targets := []Target{}

	for _, record := range records {
		target, err := identify(record)

		if err != nil {
			if selectors.ContainerID != "" {
				return nil, err
			}

			continue
		}

		if !matches(target, selectors) || (!all && target.State != "running") ||
			(action != "" && !eligible(target, action, selectors.ContainerID != "")) {
			continue
		}

		targets = append(targets, target)
	}

	sort.Slice(targets, func(i, j int) bool { return targets[i].ID < targets[j].ID })
	return targets, nil
}

func (app LifecycleComponentApplication) revalidate(ctx context.Context, selectors Selectors, action string, selected Target) (Target, error) {
	record, err := app.Runtime.Inspect(ctx, selected.ID)

	if err != nil {
		return Target{}, fmt.Errorf("selected container disappeared or is unreadable: %w", err)
	}

	current, err := identify(record)

	if err != nil || !reflect.DeepEqual(current, selected) || !matches(current, selectors) || !eligible(current, action, selectors.ContainerID != "") {
		return Target{}, fmt.Errorf("selected container %s changed or no longer matches; refusing action without fallback", selected.ID)
	}

	return current, nil
}

// ValidateExec returns only the revalidated exact ID for the driving process adapter.
func (app LifecycleComponentApplication) ValidateExec(ctx context.Context, selectors Selectors, selected Target) (string, error) {
	current, err := app.revalidate(ctx, selectors, "exec", selected)
	return current.ID, err
}

func (app LifecycleComponentApplication) Stop(ctx context.Context, selectors Selectors, selected Target) (bool, error) {
	current, err := app.revalidate(ctx, selectors, "stop", selected)

	if err != nil {
		return false, err
	}

	if stopped(current.State) {
		return true, nil
	}

	return false, app.Runtime.Stop(ctx, current.ID)
}

func (app LifecycleComponentApplication) Down(ctx context.Context, selectors Selectors, selected Target) error {
	current, err := app.revalidate(ctx, selectors, "down", selected)

	if err != nil {
		return err
	}

	if current.State == "running" {
		if err := app.Runtime.Stop(ctx, current.ID); err != nil {
			return err
		}

		record, err := app.Runtime.Inspect(ctx, current.ID)

		if err != nil {
			return fmt.Errorf("reinspect stopped container before removal: %w", err)
		}

		afterStop, err := identify(record)

		if err != nil || !stopped(afterStop.State) {
			return fmt.Errorf("container %s is not verifiably stopped; refusing removal", current.ID)
		}

		afterStop.State = current.State

		if !reflect.DeepEqual(afterStop, current) {
			return fmt.Errorf("container %s identity changed after stop; refusing removal", current.ID)
		}
	}

	return app.Runtime.Remove(ctx, current.ID)
}
