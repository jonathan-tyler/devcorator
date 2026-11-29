package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"text/tabwriter"

	"github.com/jonathan-tyler/devcorator/components/lifecycle"
	"github.com/jonathan-tyler/devcorator/components/overlayprofiles"
)

type lifecycleInvocation struct {
	selectors       lifecycle.LifecycleSelectors
	engine, compose string
	all, json, help bool
	hasCommand      bool
	pick            bool
	native          []string
}

func lifecyclePath(path string) (string, error) {
	if !validPath(path) {
		return "", fmt.Errorf("selector requires a nonempty path")
	}

	return filepath.Abs(path)
}

func parseLifecycle(args []string) (lifecycleInvocation, error) {
	result := lifecycleInvocation{}
	action := args[0]

	for index := 1; index < len(args); index++ {
		argument := args[index]

		if action == "exec" && (argument == "--" || !strings.HasPrefix(argument, "-")) {
			result.hasCommand = argument != "--" || index+1 < len(args)
			result.native = append(result.native, args[index:]...)
			break
		}

		key, value, inline := strings.Cut(argument, "=")

		switch key {
		case "--pick":
			if action == "list" || inline {
				return result, fmt.Errorf("--pick is a valueless stop, down or exec option")
			}

			result.pick = true
		case "--help", "-h":
			if !inline && index+1 < len(args) && (args[index+1] == "true" || args[index+1] == "false") {
				index++
				value, inline = args[index], true
			}

			if inline && value != "true" && value != "false" {
				return result, fmt.Errorf("%s requires a boolean", key)
			}

			result.help = !inline || value != "false"
		case "--all", "--json":
			if action != "list" || (inline && value != "true" && value != "false") {
				return result, fmt.Errorf("%s is a boolean list option", key)
			}

			if key == "--all" {
				result.all = !inline || value == "true"
			} else {
				result.json = !inline || value == "true"
			}
		case "--container-id", "--workspace-folder", "--config", "--override-config", "--docker-path", "--docker-compose-path":
			if action == "list" && (key == "--container-id" || key == "--config" || key == "--override-config") {
				return result, fmt.Errorf("list accepts workspace selection, not %s", key)
			}

			if !inline {
				index++

				if index >= len(args) {
					return result, fmt.Errorf("%s requires a value", key)
				}

				value = args[index]
			}

			if !validPath(value) {
				return result, fmt.Errorf("%s requires a nonempty value", key)
			}

			switch key {
			case "--container-id":
				if result.selectors.ContainerID != "" && result.selectors.ContainerID != value {
					return result, fmt.Errorf("contradictory container IDs")
				}

				result.selectors.ContainerID = value
			case "--workspace-folder", "--config", "--override-config":
				path, err := lifecyclePath(value)

				if err != nil {
					return result, err
				}

				selector := &result.selectors.ConfigFile

				if key == "--workspace-folder" {
					selector = &result.selectors.WorkspaceFolder
				}

				if *selector != "" && *selector != path {
					return result, fmt.Errorf("contradictory %s selectors", key)
				}

				*selector = path
			case "--docker-path", "--docker-compose-path":
				if !filepath.IsAbs(value) && strings.ContainsRune(value, filepath.Separator) {
					var err error
					value, err = filepath.Abs(value)

					if err != nil {
						return result, err
					}
				}

				if key == "--docker-path" {
					result.engine = value
				} else {
					result.compose = value
				}
			}
		default:
			if action != "exec" || key == "--overlay" || key == "--auth-secret" || key == "--additional-features" || key == "--id-label" {
				return result, fmt.Errorf("unsupported %s option %q", action, key)
			}

			result.native = append(result.native, argument)
			end := nativeOptionEnd(action, args, index)
			result.native = append(result.native, args[index+1:end]...)
			index = end - 1
		}
	}

	if result.selectors.WorkspaceFolder == "" && (action == "list" || (result.selectors.ConfigFile == "" && result.selectors.ContainerID == "")) {
		var err error
		result.selectors.WorkspaceFolder, err = filepath.Abs(".")

		if err != nil {
			return result, err
		}
	}

	return result, nil
}

func targetDescription(target lifecycle.LifecycleTarget) string {
	config := "unknown"

	if target.ConfigFile != nil {
		config = *target.ConfigFile
	}

	return fmt.Sprintf("%s\t%s\t%s\t%s\t%s", terminalText(target.ID), terminalText(target.Name), terminalText(target.State), terminalText(target.WorkspaceFolder), terminalText(config))
}

func runLifecycle(args []string, stdout, stderr io.Writer) int {
	invocation, err := parseLifecycle(args)

	if err != nil {
		fmt.Fprintf(stderr, "devcorator: %v\n", err)
		return 2
	}

	action := args[0]

	if invocation.help {
		fmt.Fprintf(stdout, "Usage: devcorator %s [--workspace-folder DIR] [--config FILE] [--container-id ID] [--docker-path ENGINE]", action)

		if action == "list" {
			fmt.Fprint(stdout, " [--all] [--json] (list uses only the workspace selector)")
		} else {
			fmt.Fprint(stdout, " [--pick]")

			if action == "exec" {
				fmt.Fprint(stdout, " [native options] [--] COMMAND [ARGS...]")
			}
		}

		fmt.Fprintln(stdout)

		if action != "list" {
			fmt.Fprintln(stdout, "Multiple eligible containers require --pick (stdin/stderr terminals) or explicit selectors such as --container-id for scripts.")
		}

		return 0
	}

	if invocation.pick {
		if err := requirePickerTerminal(); err != nil {
			return reportProcessError(err, stderr)
		}
	}

	settings, err := readSettings()

	if err != nil {
		return reportProcessError(err, stderr)
	}

	if invocation.engine == "" {
		invocation.engine = settings.DockerPath
	}

	if invocation.compose == "" {
		invocation.compose = settings.DockerComposePath
	}

	component := lifecycle.CreateRuntimeLifecycleComponent(invocation.engine, stderr)
	ctx := context.Background()

	if action == "list" {
		targets, err := component.List(ctx, invocation.selectors.WorkspaceFolder, invocation.all)

		if err != nil {
			return reportProcessError(err, stderr)
		}

		if invocation.json {
			return reportProcessError(json.NewEncoder(stdout).Encode(targets), stderr)
		}

		table := tabwriter.NewWriter(stdout, 0, 4, 2, ' ', 0)
		fmt.Fprintln(table, "ID\tNAME\tSTATE\tWORKSPACE\tCONFIG")

		for _, target := range targets {
			fmt.Fprintln(table, targetDescription(target))
		}

		return reportProcessError(table.Flush(), stderr)
	}

	if action == "exec" {
		if !invocation.hasCommand {
			fmt.Fprintln(stderr, "devcorator: exec requires COMMAND [ARGS...]")
			return 2
		}

		if err := overlayprofiles.AdmitInstalledCLI(ctx, stderr); err != nil {
			return reportProcessError(err, stderr)
		}
	}

	var targets []lifecycle.LifecycleTarget

	switch action {
	case "stop":
		targets, err = component.StopCandidates(ctx, invocation.selectors)
	case "down":
		targets, err = component.DownCandidates(ctx, invocation.selectors)
	case "exec":
		targets, err = component.ExecCandidates(ctx, invocation.selectors)
	}

	if err != nil {
		return reportProcessError(err, stderr)
	}

	selected := targets[0]

	if len(targets) > 1 {
		if !invocation.pick {
			return reportProcessError(fmt.Errorf("multiple eligible containers; use --pick for terminal selection or --container-id for scripts"), stderr)
		}

		choices := make([]pickerChoice, 0, len(targets))

		for _, target := range targets {
			choices = append(choices, pickerChoice{Key: target.ID, Text: strings.ReplaceAll(targetDescription(target), "\t", " | ")})
		}

		key, err := pick("Select workspace container (or supply --container-id)", choices)

		if err != nil {
			return reportProcessError(fmt.Errorf("container selection: %w; supply --container-id for scripts", err), stderr)
		}

		for _, target := range targets {
			if target.ID == key {
				selected = target
			}
		}
	}

	unchanged := false
	selectedID := selected.ID

	switch action {
	case "stop":
		unchanged, err = component.Stop(ctx, invocation.selectors, selected)
	case "down":
		err = component.Down(ctx, invocation.selectors, selected)
	case "exec":
		selectedID, err = component.ValidateExec(ctx, invocation.selectors, selected)
	}

	if err != nil {
		return reportProcessError(err, stderr)
	}

	if action == "exec" {
		forwarded := []string{"exec", "--docker-path", invocation.engine, "--docker-compose-path", invocation.compose, "--container-id", selectedID}
		forwarded = append(forwarded, invocation.native...)
		return delegate(forwarded, stdout, stderr)
	}

	if unchanged {
		fmt.Fprintf(stdout, "%s is already stopped; unchanged\n", selected.ID)
	} else {
		fmt.Fprintf(stdout, "%s: %s\n", action, selected.ID)
	}

	return 0
}
