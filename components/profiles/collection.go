package profiles

import (
	"github.com/jonathan-tyler/devcorator/components/profiles/internal/core"
	"github.com/jonathan-tyler/devcorator/components/profiles/internal/infrastructure"
)

type LaunchMode = core.LaunchMode
type Profile = core.Profile

const (
	ProjectMode  = core.ProjectMode
	PortableMode = core.PortableMode
)

// DiscoverProfiles reads immediate child directories and reports invalid or ineligible entries.
// It neither stages a definition nor invokes external tools.
func DiscoverProfiles(directory string, mode LaunchMode) ([]Profile, []error, error) {
	return infrastructure.DiscoverProfiles(directory, mode)
}

// ResolveProfile applies the same eligibility policy to an explicit directory selection.
func ResolveProfile(folder string, mode LaunchMode) (Profile, error) {
	return infrastructure.ResolveProfile(folder, mode)
}
