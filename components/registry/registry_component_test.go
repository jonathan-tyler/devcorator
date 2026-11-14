package registry_test

import (
	"context"
	"strings"
	"testing"

	"github.com/jonathan-tyler/devcorator/components/registry"
)

func TestNamedOperationsRejectInvalidInstance(t *testing.T) {
	component := registry.RegistryComponent{}
	instance := registry.Instance{Port: 0, ContainerName: "invalid-port", DataVolume: "invalid-port-data"}

	for _, operation := range []struct {
		name string
		run  func(context.Context, registry.Instance) (registry.Report, error)
	}{
		{"build", component.Build},
		{"start", component.Start},
		{"stop", component.Stop},
		{"status", component.Status},
	} {
		t.Run(operation.name, func(t *testing.T) {
			report, err := operation.run(context.Background(), instance)

			if err == nil || !strings.Contains(err.Error(), "port must be") {
				t.Fatalf("expected instance validation before engine access, got %v", err)
			}

			if report.Instance != instance || report.State != "" || report.ContainerID != "" || report.ManagedID != "" {
				t.Fatalf("invalid instance should not produce a lifecycle result: %+v", report)
			}
		})
	}
}
