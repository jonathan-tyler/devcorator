// Package overlayprofiles owns source-preserving application of one overlay profile.
package overlayprofiles

import (
	"context"

	"github.com/jonathan-tyler/devcorator/components/overlayprofiles/internal/core"
)

type OverlayProfilesApplyRequest = core.ApplyRequest
type OverlayProfilesEnvironment = core.Environment

// SupportedDevContainerCLI returns the tested Dev Container CLI version.
func SupportedDevContainerCLI() string {
	return core.SupportedDevContainerCLI()
}

type OverlayProfilesComponent interface {
	Apply(context.Context, OverlayProfilesApplyRequest) (OverlayProfilesEnvironment, error)
}

var _ OverlayProfilesComponent = core.OverlayProfilesComponentApplication{}
