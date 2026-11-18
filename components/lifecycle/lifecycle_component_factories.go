package lifecycle

import (
	"io"

	"github.com/jonathan-tyler/devcorator/components/lifecycle/internal/core"
	"github.com/jonathan-tyler/devcorator/components/lifecycle/internal/infrastructure"
)

func CreateRuntimeLifecycleComponent(engine string, diagnostics io.Writer) LifecycleComponent {
	return LifecycleComponent{application: core.LifecycleComponentApplication{Runtime: infrastructure.Runtime{Engine: engine, Diagnostics: diagnostics}}}
}
