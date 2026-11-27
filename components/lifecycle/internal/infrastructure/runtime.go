package infrastructure

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os/exec"
	"strings"

	"github.com/jonathan-tyler/devcorator/components/lifecycle/internal/core"
)

type Runtime struct {
	Engine      string
	Diagnostics io.Writer
}

var _ core.Runtime = Runtime{}

func (runtime Runtime) command(ctx context.Context, args ...string) ([]byte, error) {
	command := exec.CommandContext(ctx, runtime.Engine, args...)
	command.Stderr = runtime.Diagnostics
	output, err := command.Output()

	if err != nil {
		return nil, fmt.Errorf("container runtime %s: %w", args[0], err)
	}

	return output, nil
}

func (runtime Runtime) IDs(ctx context.Context) ([]string, error) {
	output, err := runtime.command(ctx, "ps", "-aq", "--no-trunc")
	return strings.Fields(string(output)), err
}

func (runtime Runtime) RunIDs(ctx context.Context, label string) ([]string, error) {
	output, err := runtime.command(ctx, "ps", "-aq", "--no-trunc", "--filter", "label="+label)
	return strings.Fields(string(output)), err
}

func (runtime Runtime) Inspect(ctx context.Context, id string) (core.Container, error) {
	if id == "" || strings.HasPrefix(id, "-") || strings.ContainsAny(id, " \t\r\n") {
		return core.Container{}, fmt.Errorf("supply a nonempty exact container ID")
	}

	output, err := runtime.command(ctx, "inspect", "--type", "container", id)

	if err != nil {
		return core.Container{}, err
	}

	var records []struct {
		ID, Name string
		State    struct {
			Status string
		}
		Config struct {
			Labels map[string]string
		}
	}

	if err := json.Unmarshal(output, &records); err != nil {
		return core.Container{}, fmt.Errorf("decode container inspection: %w", err)
	}

	if len(records) != 1 || records[0].ID == "" || records[0].State.Status == "" {
		return core.Container{}, fmt.Errorf("runtime inspection must identify exactly one container and its state")
	}

	record := records[0]
	return core.Container{ID: record.ID, Name: strings.TrimPrefix(record.Name, "/"), State: record.State.Status, Labels: record.Config.Labels}, nil
}

func (runtime Runtime) Stop(ctx context.Context, id string) error {
	_, err := runtime.command(ctx, "stop", id)
	return err
}

func (runtime Runtime) Remove(ctx context.Context, id string) error {
	// No force, volume removal, Compose teardown or other resource operation.
	_, err := runtime.command(ctx, "rm", id)
	return err
}
