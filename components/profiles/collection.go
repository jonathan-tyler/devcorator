package profiles

import (
	"github.com/jonathan-tyler/devcorator/components/profiles/internal/core"
	"github.com/jonathan-tyler/devcorator/components/profiles/internal/infrastructure"
)

type Profile = core.Profile

// DiscoverProfiles reads immediate child directories and reports invalid entries.
// It neither stages a definition nor invokes external tools.
func DiscoverProfiles(directory string) ([]Profile, []error, error) {
	return infrastructure.DiscoverProfiles(directory)
}

// ResolveProfile validates an explicit directory selection.
func ResolveProfile(folder string) (Profile, error) {
	return infrastructure.ResolveProfile(folder)
}
