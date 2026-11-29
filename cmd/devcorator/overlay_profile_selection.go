package main

import (
	"fmt"
	"io"
	"strconv"

	"github.com/jonathan-tyler/devcorator/components/overlayprofiles"
)

func selectOverlayProfile(invocation *invocation, collection string, diagnostics io.Writer) error {
	if invocation.overlayProfileFolder != "" {
		profile, err := overlayprofiles.ResolveOverlayProfile(invocation.overlayProfileFolder)

		if err != nil {
			return err
		}

		invocation.overlayProfileFolder = profile.Folder
		return nil
	}

	if !invocation.pick {
		return nil
	}

	eligible, issues, err := overlayprofiles.DiscoverOverlayProfiles(collection)

	if err != nil {
		return err
	}

	for _, issue := range issues {
		fmt.Fprintf(diagnostics, "Warning: ignored overlay profile candidate: %v\n", issue)
	}

	if len(eligible) == 0 {
		return fmt.Errorf("no eligible overlay profiles in %s; create a child directory with devcontainer.json containing native features, configure overlayProfilesDirectory, or pass --overlay DIR", collection)
	}

	selected := 0

	if len(eligible) > 1 {
		choices := make([]pickerChoice, len(eligible))

		for index, profile := range eligible {
			choices[index] = pickerChoice{Key: strconv.Itoa(index), Text: fmt.Sprintf("%s — overlay profile %q", profile.Name, profile.Folder)}
		}

		key, err := pick("Select overlay profile", choices)

		if err != nil {
			return err
		}

		selected, err = strconv.Atoi(key)

		if err != nil || selected < 0 || selected >= len(eligible) {
			return fmt.Errorf("picker returned an unknown overlay profile key")
		}
	}

	invocation.overlayProfileFolder = eligible[selected].Folder
	fmt.Fprintf(diagnostics, "Selected overlay profile %q — path %q\n", eligible[selected].Name, invocation.overlayProfileFolder)
	return nil
}
