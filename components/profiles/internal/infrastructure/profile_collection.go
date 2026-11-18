package infrastructure

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/jonathan-tyler/devcorator/components/profiles/internal/core"
)

func ResolveProfile(folder string, mode core.LaunchMode) (core.Profile, error) {
	absolute, err := filepath.Abs(folder)

	if err != nil {
		return core.Profile{}, err
	}

	canonical, err := filepath.EvalSymlinks(absolute)

	if err != nil {
		return core.Profile{}, err
	}

	path := filepath.Join(canonical, "devcontainer.json")
	info, err := os.Stat(path)

	if err != nil {
		return core.Profile{}, err
	}

	if !info.Mode().IsRegular() {
		return core.Profile{}, fmt.Errorf("profile definition must be a regular file: %s", path)
	}

	object, err := readObject(path)

	if err != nil {
		return core.Profile{}, err
	}

	profile, err := core.ProfileForMode(object, mode)
	profile.Folder = canonical

	if profile.Name == "" {
		profile.Name = filepath.Base(canonical)
	}

	return profile, err
}

func DiscoverProfiles(directory string, mode core.LaunchMode) ([]core.Profile, []error, error) {
	entries, err := os.ReadDir(directory)

	if os.IsNotExist(err) {
		return nil, nil, nil
	}

	if err != nil {
		return nil, nil, fmt.Errorf("read profile collection %s: %w", directory, err)
	}

	var profiles []core.Profile
	var issues []error

	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}

		folder := filepath.Join(directory, entry.Name())
		profile, err := ResolveProfile(folder, mode)

		if err != nil {
			issues = append(issues, fmt.Errorf("profile %s: %w", folder, err))
			continue
		}

		profiles = append(profiles, profile)
	}

	return profiles, issues, nil
}
