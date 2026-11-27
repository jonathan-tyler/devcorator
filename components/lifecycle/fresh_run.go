package lifecycle

import (
	"context"
)

// RunFresh verifies invocation ownership before execution and reports cleanup independently.
// Launch returns the native ID, whether it reached the allocation boundary, and its error.
func (component LifecycleComponent) RunFresh(ctx context.Context, remove bool,
	launch func(context.Context, string) (string, bool, error), execute func(context.Context, string) error,
) (operationErr, cleanupErr error) {
	return component.application.RunFresh(ctx, remove, launch, execute)
}
