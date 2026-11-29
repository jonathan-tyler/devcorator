package overlayprofiles

import (
	"github.com/jonathan-tyler/devcorator/components/overlayprofiles/internal/core"
	"github.com/jonathan-tyler/devcorator/components/overlayprofiles/internal/infrastructure"
)

type OverlayProfile = core.OverlayProfile

// DiscoverOverlayProfiles reads immediate child directories and reports invalid entries.
// It neither stages a definition nor invokes external tools.
func DiscoverOverlayProfiles(directory string) ([]OverlayProfile, []error, error) {
	return infrastructure.DiscoverOverlayProfiles(directory)
}

// ResolveOverlayProfile validates an explicit directory selection.
func ResolveOverlayProfile(folder string) (OverlayProfile, error) {
	return infrastructure.ResolveOverlayProfile(folder)
}
