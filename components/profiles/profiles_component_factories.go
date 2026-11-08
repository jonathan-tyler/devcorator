package profiles

import (
	"io"

	"github.com/jonathan-tyler/devcorator/components/profiles/internal/core"
	"github.com/jonathan-tyler/devcorator/components/profiles/internal/infrastructure"
)

func CreateLocalProfilesComponent(diagnostics io.Writer) ProfilesComponent {
	adapter := infrastructure.Local{Diagnostics: diagnostics}

	return ProfilesComponent{application: core.Application{Sources: adapter, Runtime: adapter}}
}
