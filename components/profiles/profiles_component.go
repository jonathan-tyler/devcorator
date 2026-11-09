// Package profiles owns source-preserving application of one native Feature profile.
package profiles

import (
	"context"

	"github.com/jonathan-tyler/devcorator/components/profiles/internal/core"
)

type ProfilesApplyRequest = core.ApplyRequest
type ProfilesEnvironment = core.Environment

type ProfilesComponent struct {
	application core.ProfilesComponentApplication
}

func (component ProfilesComponent) Apply(ctx context.Context, request ProfilesApplyRequest) (ProfilesEnvironment, error) {
	return component.application.Apply(ctx, request)
}
