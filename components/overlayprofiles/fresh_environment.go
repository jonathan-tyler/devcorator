package overlayprofiles

import (
	"context"
	"io"

	"github.com/jonathan-tyler/devcorator/components/overlayprofiles/internal/infrastructure"
)

type FreshEnvironment = infrastructure.FreshEnvironment

// MissingProjectDefinition reports an ordinary project lookup with no definition.
type MissingProjectDefinition = infrastructure.MissingProjectDefinition

// LaunchFresh prepares and starts one isolated native definition using the caller's
// invocation label. The caller has admitted the CLI and owns runtime disposition.
func LaunchFresh(ctx context.Context, request OverlayProfilesApplyRequest, label string, diagnostics io.Writer) (FreshEnvironment, error) {
	native := infrastructure.NativeEnvironment{Diagnostics: diagnostics, Engine: request.DockerPath}
	return native.LaunchFresh(ctx, request, label)
}
