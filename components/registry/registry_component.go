// Package registry owns local registry lifecycle behind one component surface.
package registry

import (
	"context"

	"github.com/jonathan-tyler/devcorator/components/registry/internal/core"
	"github.com/jonathan-tyler/devcorator/components/registry/internal/infrastructure"
)

type Instance = core.Instance
type Report = core.Report

type RegistryComponent struct{}

func (RegistryComponent) Build(ctx context.Context, instance Instance) (Report, error) {
	return application().Build(ctx, instance)
}

func (RegistryComponent) Start(ctx context.Context, instance Instance) (Report, error) {
	return application().Start(ctx, instance)
}

func (RegistryComponent) Stop(ctx context.Context, instance Instance) (Report, error) {
	return application().Stop(ctx, instance)
}

func (RegistryComponent) Status(ctx context.Context, instance Instance) (Report, error) {
	return application().Status(ctx, instance)
}

func application() core.RegistryComponentApplication {
	return core.RegistryComponentApplication{Engine: infrastructure.Podman{}, Readiness: infrastructure.HTTP{}}
}
