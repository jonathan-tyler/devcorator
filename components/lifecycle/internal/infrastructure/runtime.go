package infrastructure

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os/exec"
	"slices"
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

// Keep the argv size bounded without splitting ordinary inventories.
const inspectBatchSize = 256

func (runtime Runtime) RunIDs(ctx context.Context, label string) ([]string, error) {
	return runtime.labeledIDs(ctx, label)
}

func (runtime Runtime) labeledIDs(ctx context.Context, label string) ([]string, error) {
	output, err := runtime.command(ctx, "ps", "-aq", "--no-trunc", "--filter", "label="+label)
	return strings.Fields(string(output)), err
}

func (runtime Runtime) WorkspaceContainers(ctx context.Context) ([]core.Container, error) {
	ids, err := runtime.labeledIDs(ctx, core.WorkspaceLabel)

	if err != nil {
		return nil, err
	}

	pending := make(map[string]int, len(ids))

	for index, id := range ids {
		if _, duplicate := pending[id]; duplicate {
			return nil, fmt.Errorf("container enumeration repeated ID %q", id)
		}

		pending[id] = index / inspectBatchSize
	}

	containers := make([]core.Container, 0, len(ids))
	batchIndex := 0

	for batch := range slices.Chunk(ids, inspectBatchSize) {
		records, err := runtime.inspect(ctx, batch)

		if err != nil {
			return nil, err
		}

		if len(records) != len(batch) {
			return nil, fmt.Errorf("container inspection returned %d records for %d enumerated IDs", len(records), len(batch))
		}

		for _, record := range records {
			index, expected := pending[record.ID]
			_, workspaceLabel := record.Labels[core.WorkspaceLabel]

			if !expected || index != batchIndex || !workspaceLabel {
				return nil, fmt.Errorf("container inspection returned an unexpected, repeated or unlabelled ID %q", record.ID)
			}

			delete(pending, record.ID)
			containers = append(containers, record)
		}

		batchIndex++
	}

	return containers, nil
}

func (runtime Runtime) Inspect(ctx context.Context, id string) (core.Container, error) {
	records, err := runtime.inspect(ctx, []string{id})

	if err != nil {
		return core.Container{}, err
	}

	if len(records) != 1 {
		return core.Container{}, fmt.Errorf("runtime inspection must identify exactly one container and its state")
	}

	return records[0], nil
}

func (runtime Runtime) inspect(ctx context.Context, ids []string) ([]core.Container, error) {
	for _, id := range ids {
		if id == "" || strings.HasPrefix(id, "-") || strings.ContainsAny(id, " \t\r\n") {
			return nil, fmt.Errorf("supply a nonempty exact container ID")
		}
	}

	output, err := runtime.command(ctx, append([]string{"inspect", "--type", "container"}, ids...)...)

	if err != nil {
		return nil, err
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
		return nil, fmt.Errorf("decode container inspection: %w", err)
	}

	containers := make([]core.Container, 0, len(records))

	for _, record := range records {
		if record.ID == "" || record.State.Status == "" {
			return nil, fmt.Errorf("runtime inspection must identify every container and its state")
		}

		containers = append(containers, core.Container{
			ID:     record.ID,
			Name:   strings.TrimPrefix(record.Name, "/"),
			State:  record.State.Status,
			Labels: record.Config.Labels,
		})
	}

	return containers, nil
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
