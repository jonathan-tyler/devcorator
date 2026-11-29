package main

import (
	"fmt"
	"io"
	"strconv"

	"github.com/jonathan-tyler/devcorator/components/overlayprofiles"
)

func selectProject(invocation *invocation, diagnostics io.Writer) error {
	if invocation.config != "" || invocation.override != "" {
		if invocation.overlayProfileFolder == "" && !invocation.pick && len(invocation.additional) == 0 {
			return nil
		}

		path := invocation.config

		if path == "" {
			path = invocation.override
		}

		workspace := ""

		if invocation.workspaceExplicit || invocation.buildPath >= 0 {
			workspace = invocation.workspace
		}

		project, err := overlayprofiles.ResolveProject(path, workspace)

		if err != nil {
			return err
		}

		invocation.workspace = project.Workspace
		return nil
	}

	if !invocation.pick {
		return nil
	}

	projects, issues, err := overlayprofiles.DiscoverProjects(invocation.workspace)

	if err != nil {
		return err
	}

	for _, issue := range issues {
		fmt.Fprintf(diagnostics, "Warning: ignored project candidate: %v\n", issue)
	}

	if len(projects) == 0 {
		return fmt.Errorf("no eligible project configurations in %s; supply --config FILE or create an ordinary Dev Container definition", invocation.workspace)
	}

	selected := 0

	if len(projects) > 1 {
		choices := make([]pickerChoice, len(projects))

		for index, project := range projects {
			choices[index] = pickerChoice{Key: strconv.Itoa(index), Text: fmt.Sprintf("%s — config %q — workspace %q", project.Name, project.Config, project.Workspace)}
		}

		key, err := pick("Select project configuration", choices)

		if err != nil {
			return err
		}

		selected, err = strconv.Atoi(key)

		if err != nil || selected < 0 || selected >= len(projects) {
			return fmt.Errorf("picker returned an unknown project key")
		}
	}

	project := projects[selected]
	invocation.config = project.Config

	if !invocation.workspaceExplicit && invocation.buildPath < 0 {
		invocation.workspace = project.Workspace
	}

	// Selection is explicit native input, even when no profile overlay is requested.
	if invocation.buildPath >= 0 {
		invocation.args[invocation.buildPath] = invocation.workspace
	}

	invocation.args = append(invocation.args, "--config", invocation.config, "--workspace-folder", invocation.workspace)
	fmt.Fprintf(diagnostics, "Selected project config %q — workspace %q\n", invocation.config, invocation.workspace)
	return nil
}
