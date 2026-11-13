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

func (RegistryComponent) Execute(ctx context.Context, action string, instance Instance) (Report, error) {
	service := core.RegistryComponentApplication{Engine: infrastructure.Podman{}, Readiness: infrastructure.HTTP{}}
	return service.Execute(ctx, action, instance)
}
