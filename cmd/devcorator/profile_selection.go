package main

import (
	"fmt"
	"io"
	"strconv"

	"github.com/jonathan-tyler/devcorator/components/profiles"
)

func selectProfile(invocation *invocation, collection string, diagnostics io.Writer) error {
	if invocation.profile != "" {
		profile, err := profiles.ResolveProfile(invocation.profile, invocation.mode)

		if err != nil {
			return err
		}

		invocation.profile = profile.Folder
		return nil
	}

	eligible, issues, err := profiles.DiscoverProfiles(collection, invocation.mode)

	if err != nil {
		return err
	}

	for _, issue := range issues {
		fmt.Fprintf(diagnostics, "Warning: ignored profile candidate: %v\n", issue)
	}

	if len(eligible) == 0 {
		return fmt.Errorf("no eligible profiles in %s; create a child directory with devcontainer.json (native features and, for portable mode, image), configure profilesDirectory, or pass --profile DIR", collection)
	}

	selected := 0

	if len(eligible) > 1 {
		choices := make([]pickerChoice, len(eligible))

		for index, profile := range eligible {
			choices[index] = pickerChoice{Key: strconv.Itoa(index), Text: fmt.Sprintf("%s — profile %q", profile.Name, profile.Folder)}
		}

		key, err := pick("Select profile", choices)

		if err != nil {
			return err
		}

		selected, err = strconv.Atoi(key)

		if err != nil || selected < 0 || selected >= len(eligible) {
			return fmt.Errorf("picker returned an unknown profile key")
		}
	}

	invocation.profile = eligible[selected].Folder
	fmt.Fprintf(diagnostics, "Selected profile %q — path %q\n", eligible[selected].Name, invocation.profile)
	return nil
}
