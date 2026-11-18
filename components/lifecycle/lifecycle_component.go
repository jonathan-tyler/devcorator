// Package lifecycle owns workspace container identity, eligibility and safe single-instance actions.
package lifecycle

import (
	"context"

	"github.com/jonathan-tyler/devcorator/components/lifecycle/internal/core"
)

type LifecycleTarget = core.Target
type LifecycleSelectors = core.Selectors

type LifecycleComponent struct {
	application core.LifecycleComponentApplication
}

func (component LifecycleComponent) List(ctx context.Context, workspace string, all bool) ([]LifecycleTarget, error) {
	return component.application.List(ctx, workspace, all)
}

func (component LifecycleComponent) StopCandidates(ctx context.Context, selectors LifecycleSelectors) ([]LifecycleTarget, error) {
	return component.application.StopCandidates(ctx, selectors)
}

func (component LifecycleComponent) DownCandidates(ctx context.Context, selectors LifecycleSelectors) ([]LifecycleTarget, error) {
	return component.application.DownCandidates(ctx, selectors)
}

func (component LifecycleComponent) ExecCandidates(ctx context.Context, selectors LifecycleSelectors) ([]LifecycleTarget, error) {
	return component.application.ExecCandidates(ctx, selectors)
}

func (component LifecycleComponent) Stop(ctx context.Context, selectors LifecycleSelectors, selected LifecycleTarget) (bool, error) {
	return component.application.Stop(ctx, selectors, selected)
}

func (component LifecycleComponent) Down(ctx context.Context, selectors LifecycleSelectors, selected LifecycleTarget) error {
	return component.application.Down(ctx, selectors, selected)
}

func (component LifecycleComponent) ValidateExec(ctx context.Context, selectors LifecycleSelectors, selected LifecycleTarget) (string, error) {
	return component.application.ValidateExec(ctx, selectors, selected)
}
