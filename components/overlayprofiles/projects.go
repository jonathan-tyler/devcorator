package overlayprofiles

import (
	"github.com/jonathan-tyler/devcorator/components/overlayprofiles/internal/core"
	"github.com/jonathan-tyler/devcorator/components/overlayprofiles/internal/infrastructure"
)

type Project = core.Project

// DiscoverProjects reads all supported layouts, isolating invalid candidates as issues.
// It does not invoke the native CLI, stage overlays, run hooks, or persist selection.
func DiscoverProjects(root string) ([]Project, []error, error) {
	var sources core.ProjectSources = infrastructure.NativeEnvironment{}
	return sources.DiscoverProjects(root)
}

// ResolveProject bypasses discovery and honors an explicit workspace over the layout-derived root.
func ResolveProject(config, workspace string) (Project, error) {
	var sources core.ProjectSources = infrastructure.NativeEnvironment{}
	return sources.ResolveProject(config, workspace)
}
