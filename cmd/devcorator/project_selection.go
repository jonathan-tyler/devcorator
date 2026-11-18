package main

import (
	"fmt"
	"io"
	"path/filepath"
	"strconv"

	"github.com/jonathan-tyler/devcorator/components/profiles"
)

func selectProject(invocation *invocation, diagnostics io.Writer) error {
	if invocation.mode == profiles.PortableMode {
		return selectPortable(invocation, diagnostics)
	}

	workspace := ""

	if invocation.workspaceExplicit || invocation.buildPath >= 0 {
		workspace = invocation.workspace
	}

	if invocation.config != "" {
		project, err := profiles.ResolveProject(invocation.config, workspace)

		if err != nil {
			return err
		}

		invocation.config, invocation.workspace = project.Config, project.Workspace
		fmt.Fprintf(diagnostics, "Selected project config %q — workspace %q\n", invocation.config, invocation.workspace)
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
		return selectPortable(invocation, diagnostics)
	}

	choices := make([]pickerChoice, len(projects), len(projects)+1)

	for index, project := range projects {
		choices[index] = pickerChoice{Key: strconv.Itoa(index), Text: fmt.Sprintf("%s — config %q — workspace %q", project.Name, project.Config, project.Workspace)}
	}

	choices = append(choices, pickerChoice{Key: "portable", Text: ". — portable — caller working directory"})
	key, err := pick("Select project configuration", choices)

	if err != nil {
		return err
	}

	if key == "portable" {
		return selectPortable(invocation, diagnostics)
	}

	selected, err := strconv.Atoi(key)

	if err != nil || selected < 0 || selected >= len(projects) {
		return fmt.Errorf("picker returned an unknown project key")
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

func selectPortable(invocation *invocation, diagnostics io.Writer) error {
	workspace, err := filepath.Abs(".")

	if err != nil {
		return err
	}

	invocation.mode = profiles.PortableMode
	invocation.workspace, invocation.config = workspace, ""
	fmt.Fprintf(diagnostics, "Selected portable workspace %q\n", workspace)
	return nil
}
