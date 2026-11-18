package main_test

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/creack/pty"
)

func projectFile(t *testing.T, root, relative, contents string) string {
	t.Helper()
	path := filepath.Join(root, relative)

	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(path, []byte(contents), 0600); err != nil {
		t.Fatal(err)
	}

	return path
}

func TestProjectLayoutsPreserveSourceAndWorkspace(t *testing.T) {
	binary := forwardingBinary(t)
	definition := `{"name":"duplicate name","build":{"context":"../context with spaces","dockerfile":"Containerfile"},"initializeCommand":["./prepare","argument with spaces"],"workspaceFolder":"/work/project","remoteUser":"developer","mounts":["source=${localWorkspaceFolder}/resource,target=/resource,type=bind"],"postCreateCommand":["./scripts/setup"],"containerEnv":{"SOURCE":"${localWorkspaceFolder}"}}`

	for _, layout := range []string{".devcontainer.json", ".devcontainer/devcontainer.json", ".devcontainer/named config/devcontainer.json"} {
		t.Run(layout, func(t *testing.T) {
			command, observation := controlledCommand(t, binary, "read-configuration", "--profile", "./profile", "--log-level=trace")
			project := filepath.Join(command.Dir, "nested project")
			config := projectFile(t, project, layout, definition)
			projectFile(t, command.Dir, "profile/devcontainer.json", `{"features":{}}`)
			projectFile(t, command.Dir, "bad/.devcontainer.json", `{malformed`)
			projectFile(t, command.Dir, ".git/hidden/.devcontainer.json", `{"image":"must-not-select"}`)
			outside := t.TempDir()
			projectFile(t, outside, ".devcontainer.json", `{"image":"must-not-follow"}`)

			if err := os.Symlink(outside, filepath.Join(command.Dir, "linked")); err != nil {
				t.Fatal(err)
			}

			var stdout bytes.Buffer
			command.Stdout = &stdout
			transcript, err := terminalSelection(t, command, "\r")

			if err != nil {
				t.Fatalf("selection: %v %s", err, transcript)
			}

			observed := observe(t, observation)
			build := observed.Config["build"].(map[string]any)

			if build["context"] != filepath.Join(filepath.Dir(config), "../context with spaces") || build["dockerfile"] != filepath.Join(filepath.Dir(config), "Containerfile") {
				t.Fatalf("build path bases lost: %v", build)
			}

			if observed.Config["workspaceMount"] != "source="+project+",target=/work/project,type=bind" || observed.Config["containerEnv"].(map[string]any)["SOURCE"] != project {
				t.Fatalf("project P confused with cwd/config/container workspace: %v", observed.Config)
			}

			initialize := observed.Config["initializeCommand"].([]any)

			if !reflect.DeepEqual(initialize[4:], []any{project, "./prepare", "argument with spaces"}) || !reflect.DeepEqual(observed.Config["postCreateCommand"], []any{"./scripts/setup"}) || observed.Config["remoteUser"] != "developer" {
				t.Fatalf("lifecycle/project semantics lost: %v", observed.Config)
			}

			if !strings.Contains(strings.Join(observed.Args, "|"), "--log-level=trace") || !strings.Contains(transcript, "ignored project candidate") || strings.Contains(stdout.String(), "Warning") {
				t.Fatalf("forwarding/streams: %v stdout=%s terminal=%s", observed.Args, &stdout, transcript)
			}

			if data, err := os.ReadFile(config); err != nil || string(data) != definition {
				t.Fatal("source changed")
			}
		})
	}
}

func TestProjectSelectionRejectsBeforeNativeEffects(t *testing.T) {
	binary := forwardingBinary(t)

	for _, count := range []int{0, 2} {
		t.Run(fmt.Sprint(count), func(t *testing.T) {
			command, observation := controlledCommand(t, binary, "up", "--profile", "./profile")
			temporary := t.TempDir()
			command.Env = append(command.Env, "TMPDIR="+temporary)
			projectFile(t, command.Dir, "profile/devcontainer.json", `{"features":{}}`)

			for index := 0; index < count; index++ {
				projectFile(t, command.Dir, fmt.Sprintf("project %d/.devcontainer.json", index), `{"image":"example.test/image:1","name":"duplicate name"}`)
			}

			var stdout, stderr bytes.Buffer
			command.Stdout, command.Stderr = &stdout, &stderr
			err := command.Run()
			expected := "requires a usable profile image"

			if count == 2 {
				expected = "multiple launch choices"
			}

			if err == nil || !strings.Contains(stderr.String(), expected) || stdout.Len() != 0 {
				t.Fatalf("wrong rejection: %v stdout=%s stderr=%s", err, &stdout, &stderr)
			}

			if _, err := os.Stat(observation); !os.IsNotExist(err) {
				t.Fatal("rejection delegated native effects")
			}

			staged, err := os.ReadDir(temporary)

			if err != nil || len(staged) != 0 {
				t.Fatalf("rejection staged state: %v %v", staged, err)
			}

			home := strings.TrimPrefix(command.Env[1], "HOME=")
			entries, err := os.ReadDir(home)

			if err != nil || len(entries) != 0 {
				t.Fatalf("selection persisted state: %v %v", entries, err)
			}
		})
	}
}

func TestExplicitConfigBypassesPickerAndWorkspaceOverridesLayout(t *testing.T) {
	binary := forwardingBinary(t)

	for _, explicitWorkspace := range []bool{false, true} {
		t.Run(fmt.Sprint(explicitWorkspace), func(t *testing.T) {
			command, observation := controlledCommand(t, binary, "build", "--profile", "./profile", "--config", "./selected project/.devcontainer/named/devcontainer.json")
			project := filepath.Join(command.Dir, "selected project")
			projectFile(t, project, ".devcontainer/named/devcontainer.json", `{"image":"selected-image"}`)
			projectFile(t, command.Dir, "other/.devcontainer.json", `{"image":"other-image"}`)
			projectFile(t, command.Dir, "profile/devcontainer.json", `{"features":{}}`)

			if explicitWorkspace {
				project = filepath.Join(command.Dir, "workspace override")

				if err := os.Mkdir(project, 0700); err != nil {
					t.Fatal(err)
				}

				command.Args = append(command.Args, "--workspace-folder", "./workspace override")
			}

			if output, err := command.CombinedOutput(); err != nil {
				t.Fatalf("explicit selection: %v %s", err, output)
			}

			observed := observe(t, observation)

			if observed.Config["image"] != "selected-image" || observed.Config["workspaceMount"] != "source="+project+",target=/workspaces/"+filepath.Base(project)+",type=bind" {
				t.Fatalf("explicit identity lost: %v", observed.Config)
			}
		})
	}
}

func terminalSelection(t *testing.T, command *exec.Cmd, keys string) (string, error) {
	t.Helper()
	return terminalChoices(t, command, []terminalInput{{"Select project configuration", keys}})
}

type terminalInput struct {
	label string
	keys  string
}

func terminalChoices(t *testing.T, command *exec.Cmd, inputs []terminalInput) (string, error) {
	t.Helper()
	master, slave, err := pty.Open()

	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = master.Close(); _ = slave.Close() })
	command.Stdin, command.Stderr = slave, slave
	command.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true, Ctty: 0}
	command.Env = append(command.Env, "TERM=xterm-256color")

	if err := command.Start(); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = command.Process.Kill() })
	transcript := make(chan string, 1)

	go func() {
		var output strings.Builder
		buffer := make([]byte, 4096)
		next := 0
		scanFrom := 0

		for {
			count, err := master.Read(buffer)
			output.Write(buffer[:count])

			if next < len(inputs) && strings.Contains(output.String()[scanFrom:], inputs[next].label) {
				_, _ = io.WriteString(master, inputs[next].keys)
				next++
				scanFrom = output.Len()
			}

			if err != nil {
				transcript <- output.String()
				return
			}
		}
	}()

	done := make(chan error, 1)
	go func() { done <- command.Wait() }()

	select {
	case err := <-done:
		_ = slave.Close()
		return <-transcript, err
	case <-time.After(10 * time.Second):
		_ = command.Process.Kill()
		_ = slave.Close()
		t.Fatal("terminal selection did not terminate")
		return "", nil
	}
}

func TestSelectedProjectRefusesUnidentifiedExistingEnvironment(t *testing.T) {
	binary := forwardingBinary(t)
	command, observation := controlledCommand(t, binary, "up", "--profile", "./profile", "--config", "./.devcontainer.json")
	projectFile(t, command.Dir, ".devcontainer.json", `{"image":"selected"}`)
	projectFile(t, command.Dir, "profile/devcontainer.json", `{"features":{}}`)
	bin := strings.TrimPrefix(command.Env[0], "PATH=")
	engine, err := os.ReadFile(filepath.Join("..", "..", "components", "profiles", "tests", "fixtures", "native-tools", "podman"))

	if err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(bin, "podman"), engine, 0700); err != nil {
		t.Fatal(err)
	}

	command.Env = append(command.Env, "PROFILE_TEST_EXISTING="+t.TempDir())
	output, err := command.CombinedOutput()

	if err == nil || !strings.Contains(string(output), "lacks source-config identity") {
		t.Fatalf("unsafe old-environment adoption: %v %s", err, output)
	}

	if _, err := os.Stat(observation); !os.IsNotExist(err) {
		t.Fatal("unidentified environment caused launch or replacement")
	}
}

func TestIntegratedTerminalPickerSelectsOpaqueIdentityAndCancelsSafely(t *testing.T) {
	binary := forwardingBinary(t)

	for _, cancel := range []bool{false, true} {
		t.Run(fmt.Sprint(cancel), func(t *testing.T) {
			command, observation := controlledCommand(t, binary, "read-configuration", "--profile", "./profile")
			temporary := t.TempDir()
			command.Env = append(command.Env, "TMPDIR="+temporary)
			projectFile(t, command.Dir, "profile/devcontainer.json", `{"features":{}}`)
			first := projectFile(t, command.Dir, "project one/.devcontainer/first/devcontainer.json", `{"name":"same name","image":"first-image"}`)
			second := projectFile(t, command.Dir, "project two/.devcontainer/second/devcontainer.json", `{"name":"same name","image":"second-image"}`)
			var stdout bytes.Buffer
			command.Stdout = &stdout
			keys := "\x1b[B\r"

			if cancel {
				keys = "\x03"
			}

			transcript, err := terminalSelection(t, command, keys)

			if cancel {
				if err == nil || stdout.Len() != 0 {
					t.Fatalf("cancellation: %v stdout=%s", err, &stdout)
				}

				if _, err := os.Stat(observation); !os.IsNotExist(err) {
					t.Fatal("cancellation delegated native effects")
				}
			} else {
				if err != nil {
					t.Fatalf("terminal picker: %v transcript=%q", err, transcript)
				}

				observed := observe(t, observation)

				if observed.Config["image"] != "second-image" || stdout.String() != "{\"outcome\":\"success\",\"containerId\":\"controlled-container\"}\n" {
					t.Fatalf("selected identity/stdout: %v %q", observed.Config, stdout.String())
				}

				if !strings.Contains(transcript, first) || !strings.Contains(transcript, second) || !strings.Contains(transcript, "same name") {
					t.Fatalf("ambiguous presentation: %q", transcript)
				}
			}

			home := strings.TrimPrefix(command.Env[1], "HOME=")
			entries, err := os.ReadDir(home)

			if err != nil || len(entries) != 0 {
				t.Fatalf("picker persisted a last choice: %v %v", entries, err)
			}

			staged, err := os.ReadDir(temporary)

			if err != nil || len(staged) != 0 {
				t.Fatalf("picker left staged state: %v %v", staged, err)
			}
		})
	}
}
