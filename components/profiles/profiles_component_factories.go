package profiles

import (
	"io"

	"github.com/jonathan-tyler/devcorator/components/profiles/internal/core"
	"github.com/jonathan-tyler/devcorator/components/profiles/internal/infrastructure"
)

func CreateNativeProfilesComponent(diagnostics io.Writer) ProfilesComponent {
	adapter := infrastructure.NativeEnvironment{Diagnostics: diagnostics}

	return ProfilesComponent{application: core.ProfilesComponentApplication{Sources: adapter, Runtime: adapter}}
}
