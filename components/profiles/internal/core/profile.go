package core

import (
	"encoding/json"
	"fmt"
	"strings"
	"unicode"
)

type LaunchMode string

const (
	ProjectMode  LaunchMode = ""
	PortableMode LaunchMode = "portable"
)

type Profile struct {
	Folder       string
	Name         string
	Image        string
	PortableOnly bool
}

// ProfileForMode validates the bounded native fragment before any dependent effects.
func ProfileForMode(object map[string]json.RawMessage, mode LaunchMode) (Profile, error) {
	if err := validateProfile(object); err != nil {
		return Profile{}, err
	}

	profile := Profile{}
	_ = json.Unmarshal(object["name"], &profile.Name)
	_ = json.Unmarshal(object["image"], &profile.Image)
	var customizations struct {
		Devcorator struct {
			PortableOnly bool `json:"portableOnly"`
		} `json:"devcorator"`
	}

	_ = json.Unmarshal(object["customizations"], &customizations)
	profile.PortableOnly = customizations.Devcorator.PortableOnly

	switch mode {
	case ProjectMode:
		if profile.PortableOnly {
			return Profile{}, fmt.Errorf("profile is portable-only; select --portable or a project-eligible profile")
		}
	case PortableMode:
		if profile.Image == "" || strings.IndexFunc(profile.Image, unicode.IsSpace) >= 0 || strings.ContainsRune(profile.Image, '\x00') {
			return Profile{}, fmt.Errorf("portable mode requires a usable profile image; configure image in devcontainer.json")
		}
	default:
		return Profile{}, fmt.Errorf("unknown launch mode %q", mode)
	}

	return profile, nil
}

func validateProfileCustomizations(raw json.RawMessage) error {
	var customizations map[string]json.RawMessage

	if json.Unmarshal(raw, &customizations) != nil || customizations == nil {
		return fmt.Errorf("profile customizations must be an object")
	}

	for owner, raw := range customizations {
		if owner != "devcorator" {
			return fmt.Errorf("unsupported profile customization %q", owner)
		}

		var options map[string]json.RawMessage

		if json.Unmarshal(raw, &options) != nil || options == nil {
			return fmt.Errorf("profile customizations.devcorator must be an object")
		}

		for key, value := range options {
			var portableOnly bool

			if key != "portableOnly" {
				return fmt.Errorf("unsupported profile customization devcorator.%s", key)
			}

			if json.Unmarshal(value, &portableOnly) != nil || string(value) == "null" {
				return fmt.Errorf("profile portableOnly must be a boolean")
			}
		}
	}

	return nil
}
