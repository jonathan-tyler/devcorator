package core

import (
	"context"
	"crypto/rand"
	"fmt"
	"strings"
	"time"
)

const runLabel = "devcorator.run"

// RunFresh owns the invocation from an initially unused label to exact-ID disposition.
// Launch and execute describe the environment and command, not cleanup policy.
func (app LifecycleComponentApplication) RunFresh(ctx context.Context, remove bool,
	launch func(context.Context, string) (string, bool, error), execute func(context.Context, string) error,
) (operationErr, cleanupErr error) {
	runtime := app.Runtime
	token := rand.Text()
	label := runLabel + "=" + token
	before, err := runtime.RunIDs(ctx, label)

	if err != nil {
		return err, nil
	}

	if len(before) != 0 {
		return fmt.Errorf("run identity is already in use; refusing to launch"), nil
	}

	if err := ctx.Err(); err != nil {
		return err, nil
	}

	var knownID string
	var attempted bool

	defer func() {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		defer cancel()

		interruptedAllocation := attempted && knownID == "" && ctx.Err() != nil
		cleanupErr = reconcileRun(cleanup, runtime, label, token, knownID, remove, interruptedAllocation)
	}()

	id, attempted, err := launch(ctx, label)

	if err != nil {
		return err, nil
	}

	if err := ctx.Err(); err != nil {
		return err, nil
	}

	if id == "" {
		return fmt.Errorf("run launch did not report a container ID"), nil
	}

	record, err := inspectRun(ctx, runtime, id, token)

	if err != nil {
		return err, nil
	}

	knownID = record.ID

	if record.State != "running" {
		return fmt.Errorf("run container %s is not running", knownID), nil
	}

	return execute(ctx, knownID), nil
}

func inspectRun(ctx context.Context, runtime Runtime, id, token string) (Container, error) {
	// Podman full IDs are 64 hexadecimal characters, never names or short IDs.
	if len(id) != 64 || strings.Trim(id, "0123456789abcdef") != "" {
		return Container{}, fmt.Errorf("run did not obtain a full container ID")
	}

	record, err := runtime.Inspect(ctx, id)

	if err != nil {
		return Container{}, err
	}

	if record.ID != id || record.Labels[runLabel] != token {
		return Container{}, fmt.Errorf("container %s is not owned by this run", id)
	}

	return record, nil
}

func findRunIDs(ctx context.Context, runtime Runtime, label string, interruptedAllocation bool) ([]string, error) {
	// The socket-backed engine can finish an in-flight allocation after the
	// launching process terminates. Give it time to expose the exact labeled ID.
	deadline := time.Now().Add(2 * time.Second)

	for {
		ids, err := runtime.RunIDs(ctx, label)

		if err != nil || len(ids) != 0 || !interruptedAllocation {
			return ids, err
		}

		if time.Now().After(deadline) {
			return nil, fmt.Errorf("allocation was interrupted before the engine exposed its ID; inspect label %s", label)
		}

		time.Sleep(100 * time.Millisecond)
	}
}

func reconcileRun(ctx context.Context, runtime Runtime, label, token, knownID string, remove, interruptedAllocation bool) error {
	ids, err := findRunIDs(ctx, runtime, label, interruptedAllocation)

	if err != nil {
		return fmt.Errorf("find this run's allocation (%s): %w", label, err)
	}

	if len(ids) == 0 && knownID == "" {
		return nil
	}

	if len(ids) != 1 || (knownID != "" && ids[0] != knownID) {
		return fmt.Errorf("cannot reconcile exact container ownership (%s; last verified ID %q); no cleanup by inference", label, knownID)
	}

	record, err := inspectRun(ctx, runtime, ids[0], token)

	if err != nil {
		return err
	}

	id := record.ID

	if !stopped(record.State) {
		if err := runtime.Stop(ctx, id); err != nil {
			return fmt.Errorf("stop %s: %w", id, err)
		}

		record, err = inspectRun(ctx, runtime, id, token)

		if err != nil {
			return err
		}

		if !stopped(record.State) {
			return fmt.Errorf("container %s did not stop", id)
		}
	}

	if remove {
		if err := runtime.Remove(ctx, id); err != nil {
			return fmt.Errorf("remove %s: %w", id, err)
		}

		remaining, err := runtime.RunIDs(ctx, label)

		if err != nil {
			return fmt.Errorf("verify removal of %s: %w", id, err)
		}

		if len(remaining) != 0 {
			return fmt.Errorf("container removal was not confirmed for %s", id)
		}
	}

	return nil
}
