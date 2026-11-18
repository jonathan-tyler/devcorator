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

func (component LifecycleComponent) Candidates(ctx context.Context, selectors LifecycleSelectors, action string) ([]LifecycleTarget, error) {
	return component.application.Candidates(ctx, selectors, action)
}

func (component LifecycleComponent) Act(ctx context.Context, selectors LifecycleSelectors, action string, selected LifecycleTarget) (bool, error) {
	return component.application.Act(ctx, selectors, action, selected)
}
