package main_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const (
	parentContainerID = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	childContainerID  = "fedcba9876543210fedcba9876543210fedcba9876543210fedcba9876543210"
)

type overlappingWorkspaces struct {
	parent, child, nested, config string
}

func newOverlappingWorkspaces(t *testing.T) overlappingWorkspaces {
	t.Helper()
	parent := t.TempDir()
	child := filepath.Join(parent, "child")
	nested := filepath.Join(child, "src")
	config := projectFile(t, child, ".devcontainer/devcontainer.json", `{"image":"example.test/child:1"}`)

	if err := os.Mkdir(nested, 0700); err != nil {
		t.Fatal(err)
	}

	return overlappingWorkspaces{parent: parent, child: child, nested: nested, config: config}
}

func (workspaces overlappingWorkspaces) subjects(parentState, childState string) []runtimeSubject {
	parent := subject(parentContainerID, workspaces.parent, workspaces.config, parentState)
	child := subject(childContainerID, workspaces.child, "/effective/devcontainer.json", childState)
	parent.Name, child.Name = "/parent-marker", "/child-marker"
	child.Config.Labels["devcorator.source-config"] = workspaces.config
	child.Config.Labels["devcorator.effective-config"] = "/effective/devcontainer.json"

	// Both inspect records expose both directories. Only the original launch
	// workspace label distinguishes workspace identity; mounts are not selectors.
	parent.Mounts = []runtimeBindMount{
		{Type: "bind", Source: workspaces.parent, Destination: "/workspace"},
		{Type: "bind", Source: workspaces.child, Destination: "/workspace/child"},
	}

	child.Mounts = []runtimeBindMount{
		{Type: "bind", Source: workspaces.child, Destination: "/workspace"},
		{Type: "bind", Source: workspaces.parent, Destination: "/project-context"},
	}

	return []runtimeSubject{parent, child}
}

func TestOverlappingWorkspaceList(t *testing.T) {
	binary := forwardingBinary(t)
	workspaces := newOverlappingWorkspaces(t)
	subjects := workspaces.subjects("running", "exited")
	input, err := json.Marshal(subjects)

	if err != nil {
		t.Fatal(err)
	}

	t.Logf("controlled runtime inspection inputs: %s", input)

	parent := map[string]string{"id": parentContainerID, "name": "parent-marker", "state": "running", "workspaceFolder": workspaces.parent, "configFile": workspaces.config}
	child := map[string]string{"id": childContainerID, "name": "child-marker", "state": "exited", "workspaceFolder": workspaces.child, "configFile": workspaces.config}

	for _, scenario := range []struct {
		name, caller string
		selectors    []string
		want         []map[string]string
	}{
		{"default parent", workspaces.parent, nil, []map[string]string{parent}},
		{"default child running only", workspaces.child, nil, []map[string]string{}},
		{"default child all", workspaces.child, []string{"--all"}, []map[string]string{child}},
		{"default nested does not ascend", workspaces.nested, []string{"--all"}, []map[string]string{}},
		{"nested selects parent", workspaces.nested, []string{"--workspace-folder", "../..", "--all"}, []map[string]string{parent}},
		{"nested selects child", workspaces.nested, []string{"--workspace-folder", "..", "--all"}, []map[string]string{child}},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			for _, format := range []string{"json", "table"} {
				t.Run(format, func(t *testing.T) {
					command, native := controlledCommand(t, binary, "list")
					command.Dir = scenario.caller
					command.Args = append(command.Args, scenario.selectors...)

					if format == "json" {
						command.Args = append(command.Args, "--json")
					}

					_, log := installLifecycleRuntime(t, command, subjects)
					var stdout, stderr bytes.Buffer
					command.Stdout, command.Stderr = &stdout, &stderr

					if err := command.Run(); err != nil || stderr.Len() != 0 {
						t.Fatalf("list: %v; stdout=%q stderr=%q", err, &stdout, &stderr)
					}

					if format == "json" {
						var got []map[string]string

						if err := json.Unmarshal(stdout.Bytes(), &got); err != nil || !reflect.DeepEqual(got, scenario.want) {
							t.Fatalf("JSON inventory = %q; want %+v; decode error: %v", &stdout, scenario.want, err)
						}
					} else {
						lines := []string{"ID NAME STATE WORKSPACE CONFIG"}

						for _, row := range scenario.want {
							lines = append(lines, strings.Join([]string{row["id"], row["name"], row["state"], row["workspaceFolder"], row["configFile"]}, " "))
						}

						got := strings.Split(strings.TrimSuffix(stdout.String(), "\n"), "\n")

						if len(got) != len(lines) {
							t.Fatalf("unexpected table rows: %q", &stdout)
						}

						for i, line := range lines {
							if !reflect.DeepEqual(strings.Fields(got[i]), strings.Fields(line)) {
								t.Fatalf("table row = %q; want %q", got[i], line)
							}
						}
					}

					effects := runtimeEffects(t, log)
					requireNoNativeLifecycleCommand(t, native)

					if len(effects) != 0 {
						t.Fatalf("list attempted mutations: %q", effects)
					}

					t.Logf("caller=%q args=%q stdout=%q runtime effects=%q", command.Dir, command.Args[1:], &stdout, effects)
				})
			}
		})
	}
}

func TestOverlappingWorkspaceExec(t *testing.T) {
	binary := forwardingBinary(t)
	workspaces := newOverlappingWorkspaces(t)
	childCommand := []string{"--", "printf", "--profile", "literal argument", "", "--config"}

	for _, scenario := range []struct {
		name, caller, target, rejection string
		selectors                       []string
		missingConfig, terminal         bool
	}{
		{
			name: "parent selectors agree", caller: workspaces.child, target: parentContainerID,
			selectors: []string{"--workspace-folder", workspaces.parent, "--config", workspaces.config, "--container-id", parentContainerID},
		},
		{
			name: "child selectors agree", caller: workspaces.nested, target: childContainerID,
			selectors: []string{"--workspace-folder", "..", "--config", workspaces.config, "--container-id", childContainerID},
		},
		{
			name: "workspace and config select child without ID", caller: workspaces.parent, target: childContainerID,
			selectors: []string{"--workspace-folder", workspaces.child, "--config", workspaces.config},
		},
		{
			name: "ID alone crosses workspace and permits missing config", caller: workspaces.parent, target: childContainerID,
			selectors: []string{"--container-id", childContainerID, "--pick"}, missingConfig: true, terminal: true,
		},
		{
			name: "parent workspace contradicts child ID even with shared config", caller: workspaces.child,
			selectors: []string{"--workspace-folder", workspaces.parent, "--config", workspaces.config, "--container-id", childContainerID},
			rejection: "no eligible exec target",
		},
		{
			name: "different config contradicts otherwise matching child", caller: workspaces.nested,
			selectors: []string{"--workspace-folder", workspaces.child, "--config", "/different.json", "--container-id", childContainerID},
			rejection: "no eligible exec target",
		},
		{
			name: "config alone remains ambiguous on a terminal", caller: workspaces.parent,
			selectors: []string{"--config", workspaces.config}, rejection: "multiple eligible containers", terminal: true,
		},
		{
			name: "nested caller does not infer a workspace", caller: workspaces.nested,
			rejection: "no eligible exec target",
		},
		{
			name: "missing config requires an ID", caller: workspaces.child, missingConfig: true,
			rejection: "no eligible exec target",
		},
		{
			name: "ID does not bypass supplied config", caller: workspaces.parent, missingConfig: true,
			selectors: []string{"--container-id", childContainerID, "--config", workspaces.config}, rejection: "no eligible exec target",
		},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			command, native := controlledCommand(t, binary, "exec")
			command.Dir = scenario.caller
			command.Args = append(command.Args, scenario.selectors...)
			command.Args = append(command.Args, childCommand...)
			command.Env = append(command.Env, "ENDPOINT_EXIT=27", "ENDPOINT_STDOUT=child command output\n")
			subjects := workspaces.subjects("running", "running")

			if scenario.missingConfig {
				subjects[1].Config.Labels = map[string]string{"devcontainer.local_folder": workspaces.child}
			}

			_, log := installLifecycleRuntime(t, command, subjects)
			var stdout, stderr bytes.Buffer
			command.Stdout, command.Stderr = &stdout, &stderr
			var err error
			var diagnostics string

			if scenario.terminal {
				home := strings.TrimPrefix(command.Env[1], "HOME=")
				projectFile(t, home, "devcorator/overlay-profiles/one/devcontainer.json", `{"features":{"example.test/features/first:1":{}}}`)
				projectFile(t, home, "devcorator/overlay-profiles/two/devcontainer.json", `{"features":{"example.test/features/second:1":{}}}`)
				diagnostics, err = terminalChoices(t, command, nil)
			} else {
				err = command.Run()
				diagnostics = stderr.String()
			}

			effects := runtimeEffects(t, log)

			if len(effects) != 0 || strings.Contains(diagnostics, "Select overlay profile") || strings.Contains(diagnostics, "Select workspace container") {
				t.Fatalf("unexpected effects or prompt: runtime=%q stderr=%q", effects, diagnostics)
			}

			exit, ok := err.(*exec.ExitError)

			if !ok {
				t.Fatalf("expected a process exit, got %v; stdout=%q stderr=%q", err, &stdout, diagnostics)
			}

			if scenario.rejection != "" {
				requireNoNativeLifecycleCommand(t, native)

				if exit.ExitCode() != 1 || stdout.Len() != 0 || !strings.Contains(diagnostics, scenario.rejection) {
					t.Fatalf("expected rejection %q: %v stdout=%q stderr=%q", scenario.rejection, err, &stdout, diagnostics)
				}

				t.Logf("caller=%q args=%q status=%d stderr=%q native command absent; runtime effects=%q", command.Dir, command.Args[1:], exit.ExitCode(), diagnostics, effects)
				return
			}

			want := append([]string{"exec", "--docker-path", "podman", "--docker-compose-path", "podman-compose", "--container-id", scenario.target}, childCommand...)
			observed := observe(t, native)

			if !reflect.DeepEqual(observed.Args, want) || exit.ExitCode() != 27 || stdout.String() != "child command output\n" || strings.TrimSpace(diagnostics) != "native diagnostics" {
				t.Fatalf("native argv=%q want=%q; %v stdout=%q stderr=%q", observed.Args, want, err, &stdout, diagnostics)
			}

			t.Logf("caller=%q args=%q native argv=%q status=%d stdout=%q stderr=%q runtime effects=%q", command.Dir, command.Args[1:], observed.Args, exit.ExitCode(), &stdout, diagnostics, effects)
		})
	}
}

func TestOverlappingWorkspaceStopAndDown(t *testing.T) {
	binary := forwardingBinary(t)
	workspaces := newOverlappingWorkspaces(t)

	for _, scenario := range []struct {
		name, action, caller, parentState, childState string
		selectors                                     []string
		effects                                       [][]string
		parentAfter, childAfter, message, rejection   string
		stale                                         bool
	}{
		{
			name: "stop parent", action: "stop", caller: workspaces.parent, parentState: "running", childState: "running",
			effects: [][]string{{"stop", parentContainerID}}, parentAfter: "exited", childAfter: "running", message: "stop: " + parentContainerID,
		},
		{
			name: "stop child", action: "stop", caller: workspaces.parent, parentState: "running", childState: "running",
			selectors: []string{"--workspace-folder", workspaces.child, "--config", workspaces.config},
			effects:   [][]string{{"stop", childContainerID}}, parentAfter: "running", childAfter: "exited", message: "stop: " + childContainerID,
		},
		{
			name: "down running child", action: "down", caller: workspaces.child, parentState: "running", childState: "running",
			effects: [][]string{{"stop", childContainerID}, {"rm", childContainerID}}, parentAfter: "running", message: "down: " + childContainerID,
		},
		{
			name: "down stopped parent", action: "down", caller: workspaces.child, parentState: "exited", childState: "running",
			selectors: []string{"--workspace-folder", workspaces.parent, "--config", workspaces.config},
			effects:   [][]string{{"rm", parentContainerID}}, childAfter: "running", message: "down: " + parentContainerID,
		},
		{
			name: "stop stopped child by exact ID is a no-op", action: "stop", caller: workspaces.parent, parentState: "running", childState: "exited",
			selectors: []string{"--container-id", childContainerID}, parentAfter: "running", childAfter: "exited", message: childContainerID + " is already stopped; unchanged",
		},
		{
			name: "stop stopped child does not fall back to running parent", action: "stop", caller: workspaces.child, parentState: "running", childState: "exited",
			parentAfter: "running", childAfter: "exited", rejection: "no eligible stop target",
		},
		{
			name: "down rejects contradictory workspace and ID", action: "down", caller: workspaces.nested, parentState: "running", childState: "running",
			selectors:   []string{"--workspace-folder", workspaces.child, "--container-id", parentContainerID, "--config", workspaces.config},
			parentAfter: "running", childAfter: "running", rejection: "no eligible down target",
		},
		{
			name: "down rejects stale child without fallback", action: "down", caller: workspaces.child, parentState: "running", childState: "running",
			stale: true, parentAfter: "running", childAfter: "running", rejection: "refusing action without fallback",
		},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			command, native := controlledCommand(t, binary, scenario.action)
			command.Dir = scenario.caller
			command.Args = append(command.Args, scenario.selectors...)

			if scenario.stale {
				command.Env = append(command.Env, "LIFECYCLE_STALE=changed")
			}

			state, log := installLifecycleRuntime(t, command, workspaces.subjects(scenario.parentState, scenario.childState))
			var stdout, stderr bytes.Buffer
			command.Stdout, command.Stderr = &stdout, &stderr
			err := command.Run()
			exitCode := 0

			if scenario.rejection != "" {
				exit, ok := err.(*exec.ExitError)

				if !ok || exit.ExitCode() != 1 || stdout.Len() != 0 || !strings.Contains(stderr.String(), scenario.rejection) {
					t.Fatalf("expected rejection %q: %v stdout=%q stderr=%q", scenario.rejection, err, &stdout, &stderr)
				}

				exitCode = exit.ExitCode()
			} else if err != nil || stdout.String() != scenario.message+"\n" || stderr.Len() != 0 {
				t.Fatalf("expected %q: %v stdout=%q stderr=%q", scenario.message, err, &stdout, &stderr)
			}

			effects := runtimeEffects(t, log)
			requireNoNativeLifecycleCommand(t, native)

			if !reflect.DeepEqual(effects, append([][]string{}, scenario.effects...)) {
				t.Fatalf("runtime effects=%q want=%q", effects, scenario.effects)
			}

			data, err := os.ReadFile(state)

			if err != nil {
				t.Fatal(err)
			}

			var after []runtimeSubject

			if err := json.Unmarshal(data, &after); err != nil {
				t.Fatal(err)
			}

			want := workspaces.subjects(scenario.parentAfter, scenario.childAfter)

			if scenario.parentAfter == "" {
				want = want[1:]
			}

			if scenario.childAfter == "" {
				want = want[:1]
			}

			if !reflect.DeepEqual(after, want) {
				t.Fatalf("runtime state=%+v want=%+v", after, want)
			}

			finalStates := make([]string, 0, len(after))

			for _, item := range after {
				finalStates = append(finalStates, fmt.Sprintf("%s:%s", item.ID, item.State.Status))
			}

			t.Logf("caller=%q args=%q status=%d stdout=%q stderr=%q runtime effects=%q final states=%q", command.Dir, command.Args[1:], exitCode, &stdout, &stderr, effects, finalStates)
		})
	}
}

func requireNoNativeLifecycleCommand(t *testing.T, native string) {
	t.Helper()

	if _, err := os.Stat(native); !os.IsNotExist(err) {
		t.Fatalf("expected no native command observation, stat error: %v", err)
	}
}
