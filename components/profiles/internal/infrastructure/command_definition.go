package infrastructure

import (
	"context"
	"os"
	"path/filepath"

	"github.com/jonathan-tyler/devcorator/components/profiles/internal/core"
)

func (native NativeEnvironment) PrepareCommand(ctx context.Context, request core.ApplyRequest) (core.Effective, string, func(), error) {
	release := func() {}
	selection, err := native.Select(request)

	if err != nil {
		return core.Effective{}, "", release, err
	}

	if _, err := core.ProfileForMode(selection.Profile, selection.Request.Mode); err != nil {
		return core.Effective{}, "", release, err
	}

	effective, err := native.PrepareDefinition(ctx, selection)

	if err != nil {
		return core.Effective{}, "", release, err
	}

	release = func() { _ = os.RemoveAll(effective.Workspace) }
	additional, err := os.ReadFile(filepath.Join(effective.Workspace, "additional-features.json"))

	if err != nil {
		release()
		return core.Effective{}, "", func() {}, err
	}

	return effective, string(additional), release, nil
}
