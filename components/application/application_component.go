// Package application describes the application's available capabilities.
package application

import "github.com/jonathan-tyler/devcorator/components/application/internal/core"

// Description is the supported application identity and capability description.
type Description = core.Description

// ApplicationComponent owns application information, independent of presentation.
type ApplicationComponent struct{}

// Describe reports capabilities without inspecting the environment or external tools.
func (ApplicationComponent) Describe() Description {
	return core.Describe()
}
