package overlayprofiles

import (
	"io"

	"github.com/jonathan-tyler/devcorator/components/overlayprofiles/internal/core"
	"github.com/jonathan-tyler/devcorator/components/overlayprofiles/internal/infrastructure"
)

func CreateNativeOverlayProfilesComponent(diagnostics io.Writer) OverlayProfilesComponent {
	adapter := infrastructure.NativeEnvironment{Diagnostics: diagnostics}

	return core.OverlayProfilesComponentApplication{Sources: adapter, Runtime: adapter, CLI: adapter, Diagnostics: diagnostics}
}
