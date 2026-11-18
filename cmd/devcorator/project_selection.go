package main

import (
	"fmt"
	"io"
	"strconv"

	"github.com/jonathan-tyler/devcorator/components/profiles"
)

func selectProject(invocation *invocation, diagnostics io.Writer) error {
	workspace := ""

	if invocation.workspaceExplicit || invocation.buildPath >= 0 {
		workspace = invocation.workspace
	}

	if invocation.config != "" || invocation.override != "" {
		path := invocation.config

		if path == "" {
			path = invocation.override
		}

		project, err := profiles.ResolveProject(path, workspace)

		if err != nil {
			return err
		}

		invocation.workspace = project.Workspace

		if invocation.config != "" {
			invocation.config = project.Config
		} else {
			invocation.override = project.Config
		}

		fmt.Fprintf(diagnostics, "Selected project config %q — workspace %q\n", project.Config, project.Workspace)
		return nil
	}

	projects, issues, err := profiles.DiscoverProjects(invocation.workspace)

	if err != nil {
		return err
	}

	for _, issue := range issues {
		fmt.Fprintf(diagnostics, "Warning: ignored project candidate: %v\n", issue)
	}

	if len(projects) == 0 {
		return fmt.Errorf("no eligible project configuration beneath %s; portable mode is not available", invocation.workspace)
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
	invocation.workspace = project.Workspace

	if workspace != "" {
		// The search root and an explicit native workspace share syntax, not inferred identity.
		resolved, err := profiles.ResolveProject(project.Config, workspace)

		if err != nil {
			return err
		}

		invocation.workspace = resolved.Workspace
	}

	fmt.Fprintf(diagnostics, "Selected project config %q — workspace %q\n", invocation.config, invocation.workspace)
	return nil
}
