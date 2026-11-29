package infrastructure

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/jonathan-tyler/devcorator/components/overlayprofiles/internal/core"
)

func ResolveOverlayProfile(folder string) (core.OverlayProfile, error) {
	absolute, err := filepath.Abs(folder)

	if err != nil {
		return core.OverlayProfile{}, err
	}

	canonical, err := filepath.EvalSymlinks(absolute)

	if err != nil {
		return core.OverlayProfile{}, err
	}

	path := filepath.Join(canonical, "devcontainer.json")
	info, err := os.Stat(path)

	if err != nil {
		return core.OverlayProfile{}, err
	}

	if !info.Mode().IsRegular() {
		return core.OverlayProfile{}, fmt.Errorf("overlay profile definition must be a regular file: %s", path)
	}

	object, err := readObject(path)

	if err != nil {
		return core.OverlayProfile{}, err
	}

	if err := core.ValidateOverlayProfile(object); err != nil {
		return core.OverlayProfile{}, err
	}

	profile := core.OverlayProfile{Folder: canonical}
	_ = json.Unmarshal(object["name"], &profile.Name)

	if profile.Name == "" {
		profile.Name = filepath.Base(canonical)
	}

	return profile, err
}

func DiscoverOverlayProfiles(directory string) ([]core.OverlayProfile, []error, error) {
	entries, err := os.ReadDir(directory)

	if os.IsNotExist(err) {
		return nil, nil, nil
	}

	if err != nil {
		return nil, nil, fmt.Errorf("read overlay profile collection %s: %w", directory, err)
	}

	var profiles []core.OverlayProfile
	var issues []error

	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}

		folder := filepath.Join(directory, entry.Name())

		if _, err := os.Stat(filepath.Join(folder, "devcontainer.json")); os.IsNotExist(err) {
			continue
		}

		profile, err := ResolveOverlayProfile(folder)

		if err != nil {
			issues = append(issues, fmt.Errorf("overlay profile %s: %w", folder, err))
			continue
		}

		profiles = append(profiles, profile)
	}

	return profiles, issues, nil
}
