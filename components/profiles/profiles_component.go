// Package profiles owns source-preserving application of one native Feature profile.
package profiles

import (
	"context"

	"github.com/jonathan-tyler/devcorator/components/profiles/internal/core"
)

type ProfilesApplyRequest = core.ApplyRequest
type ProfilesEnvironment = core.Environment

// SupportedDevContainerCLI returns the exact version admitted by profile application.
func SupportedDevContainerCLI() string {
	return core.SupportedDevContainerCLI()
}

type ProfilesComponent interface {
	Apply(context.Context, ProfilesApplyRequest) (ProfilesEnvironment, error)
}

var _ ProfilesComponent = core.ProfilesComponentApplication{}
