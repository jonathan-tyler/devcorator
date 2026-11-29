package main_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/creack/pty"
	"github.com/jonathan-tyler/devcorator/components/overlayprofiles"
)

type processObservation struct {
	Args          []string
	Cwd           string
	Config        map[string]any
	Features      map[string]json.RawMessage
	Metadata      map[string]map[string]any
	MetadataBytes map[string]string
	Engine        string
	Payloads      map[string]string
	Terminal      []bool
	Input         string
	Lock          string
}

func TestMain(m *testing.M) {
	if os.Getenv("FRESH_STATE") != "" {
		os.Exit(freshEndpoint())
	}

	if os.Getenv("LIFECYCLE_STATE") != "" && filepath.Base(os.Args[0]) != "devcontainer" {
		lifecycleRuntimeEndpoint()
	}

	if os.Getenv("DEVCORATOR_PROCESS_ENDPOINT") == "1" {
		if filepath.Base(os.Args[0]) == "engine" {
			os.Exit(controlledEngine())
		}

		if len(os.Args) == 2 && os.Args[1] == "--version" {
			fmt.Println(overlayprofiles.SupportedDevContainerCLI())
			os.Exit(0)
		}

		cwd, _ := os.Getwd()
		observation := processObservation{
			Args: os.Args[1:], Cwd: cwd, Metadata: map[string]map[string]any{},
			MetadataBytes: map[string]string{}, Payloads: map[string]string{}, Engine: os.Getenv("DEVCORATOR_DOCKER_PATH"),
		}

		for _, stream := range []*os.File{os.Stdin, os.Stdout, os.Stderr} {
			_, _, err := pty.Getsize(stream)
			observation.Terminal = append(observation.Terminal, err == nil)
		}

		if os.Getenv("ENDPOINT_READ_INPUT") == "1" {
			input, _ := io.ReadAll(os.Stdin)
			observation.Input = string(input)
		}

		if os.Getenv("ENDPOINT_LOOKUP") == "1" {
			workspace := cwd
			config, override := "", ""

			for index := 1; index+1 < len(os.Args); index++ {
				switch os.Args[index] {
				case "--workspace-folder":
					workspace = os.Args[index+1]
				case "--config":
					config = os.Args[index+1]
				case "--override-config":
					override = os.Args[index+1]
				}
			}

			if config == "" {
				config = filepath.Join(workspace, ".devcontainer", "devcontainer.json")

				if _, err := os.Stat(config); os.IsNotExist(err) {
					config = filepath.Join(workspace, ".devcontainer.json")
				}
			}

			if override != "" {
				config = override
			}

			data, err := os.ReadFile(config)

			if err != nil || json.Unmarshal(data, &observation.Config) != nil {
				fmt.Fprintln(os.Stderr, "controlled native configuration lookup failed")
				os.Exit(41)
			}
		}

		for index, argument := range os.Args[1:] {
			if (argument == "--config" || argument == "--override-config") && index+2 < len(os.Args) {
				path := os.Args[index+2]
				data, _ := os.ReadFile(path)
				_ = json.Unmarshal(data, &observation.Config)

				var object map[string]json.RawMessage

				_ = json.Unmarshal(data, &object)
				_ = json.Unmarshal(object["features"], &observation.Features)
				lock, _ := os.ReadFile(filepath.Join(filepath.Dir(path), "devcontainer-lock.json"))
				observation.Lock = string(lock)

				if features, ok := observation.Config["features"].(map[string]any); ok {
					for reference := range features {
						if strings.HasPrefix(reference, "./") {
							metadata, _ := os.ReadFile(filepath.Join(filepath.Dir(path), reference, "devcontainer-feature.json"))
							observation.MetadataBytes[reference] = string(metadata)

							var object map[string]any
							_ = json.Unmarshal(metadata, &object)
							observation.Metadata[reference] = object
							payload, err := os.ReadFile(filepath.Join(filepath.Dir(path), reference, "home", "marker"))

							if err == nil {
								observation.Payloads[reference] = string(payload)
							}
						}
					}
				}
			}
		}

		if log := os.Getenv("BUILD_OBSERVATIONS"); log != "" {
			if err := recordBuildCall(log, observation); err != nil {
				fmt.Fprintf(os.Stderr, "controlled build observation: %v\n", err)
				os.Exit(1)
			}
		}

		data, _ := json.Marshal(observation)
		_ = os.WriteFile(os.Getenv("OBSERVATION"), data, 0600)

		if os.Getenv("ENDPOINT_SIGNAL") == "1" {
			signals := make(chan os.Signal, 1)
			signal.Notify(signals, syscall.SIGTERM)
			_ = os.WriteFile(os.Getenv("READY"), []byte("ready"), 0600)
			<-signals
			signal.Reset(syscall.SIGTERM)
			_ = syscall.Kill(os.Getpid(), syscall.SIGTERM)
			select {}
		}

		nativeTerminalObservation()

		if os.Getenv("ENDPOINT_STDIN") == "1" {
			_, _ = io.Copy(os.Stdout, os.Stdin)
		}

		if phase := os.Getenv("ENGINE_PHASE"); phase != "" {
			_ = os.WriteFile(phase, []byte("after"), 0600)
		}

		output := os.Getenv("ENDPOINT_STDOUT")

		if output == "" {
			output = "{\"outcome\":\"success\",\"containerId\":\"controlled-container\"}\n"
		}

		fmt.Fprint(os.Stdout, output)
		fmt.Fprint(os.Stderr, "native diagnostics\n")
		code, _ := strconv.Atoi(os.Getenv("ENDPOINT_EXIT"))
		os.Exit(code)
	}

	os.Exit(m.Run())
}

func TestOverlayProfileOperationsStageLocalFeaturesAndPreserveSources(t *testing.T) {
	binary := forwardingBinary(t)

	for _, operation := range []string{"up", "build", "read-configuration"} {
		t.Run(operation, func(t *testing.T) {
			profile := t.TempDir()
			command, path := controlledCommand(t, binary, operation, "--config", "./.devcontainer.json", "--overlay", profile, "--additional-features", `{"https://example.test/extra.tgz?version=1":true,"./extra":{}}`)
			bin := strings.TrimPrefix(command.Env[0], "PATH=")
			podman, err := os.ReadFile(filepath.Join("..", "..", "components", "overlayprofiles", "tests", "fixtures", "native-tools", "podman"))

			if err != nil {
				t.Fatal(err)
			}

			if err := os.WriteFile(filepath.Join(bin, "podman"), podman, 0700); err != nil {
				t.Fatal(err)
			}

			if operation == "up" {
				engine := filepath.Join(command.Dir, "caller tools", "engine")

				if err := os.MkdirAll(filepath.Dir(engine), 0700); err != nil {
					t.Fatal(err)
				}

				if err := os.WriteFile(engine, podman, 0700); err != nil {
					t.Fatal(err)
				}

				command.Args = append(command.Args, "--docker-path", "./caller tools/engine", "--docker-compose-path", "./absent compose provider")
			}

			project := `{"build":{"dockerfile":"Containerfile","context":"."},"initializeCommand":["printf","hello"],"features":{"https://example.test/project.tgz":{},"./project":{}},"overrideFeatureInstallOrder":["./project","https://example.test/extra.tgz?version=1"]}`
			config := filepath.Join(command.Dir, ".devcontainer.json")
			fragment := `{"features":{"./ordered":{},"./support":{},"https://example.test/profile.tgz":false,"opaque-native-reference":{}}}`
			sources := map[string]string{
				config: project,
				filepath.Join(command.Dir, ".devcontainer-lock.json"):              `{"features":{}}`,
				filepath.Join(command.Dir, "project", "devcontainer-feature.json"): `{"id":"project"}`,
				filepath.Join(command.Dir, "extra", "devcontainer-feature.json"):   `{"id":"additional"}`,
				filepath.Join(profile, "devcontainer.json"):                        fragment,
				filepath.Join(profile, "ordered", "devcontainer-feature.json"):     `{"id":"ordered","installsAfter":["./support","https://example.test/profile.tgz"],"dependsOn":{"https://example.test/dependency.tgz":{}}}`,
				filepath.Join(profile, "support", "devcontainer-feature.json"):     `{"id":"support"}`,
			}

			for source, data := range sources {
				if err := os.MkdirAll(filepath.Dir(source), 0700); err != nil {
					t.Fatal(err)
				}

				if err := os.WriteFile(source, []byte(data), 0600); err != nil {
					t.Fatal(err)
				}
			}

			temporary := t.TempDir()
			command.Env = append(command.Env, "TMPDIR="+temporary)
			output, err := command.CombinedOutput()

			if err != nil {
				t.Fatalf("profile %s: %v %s", operation, err, output)
			}

			observed := observe(t, path)

			if observed.Config["image"] != nil || observed.Lock != `{"features":{}}` {
				t.Fatalf("profile image replaced build or project lock was lost: %v %q", observed.Config, observed.Lock)
			}

			if operation == "up" && observed.Engine != filepath.Join(command.Dir, "caller tools/engine") {
				t.Fatalf("explicit caller-relative engine was not selected: %q", observed.Engine)
			}

			if operation == "up" && !strings.Contains(strings.Join(observed.Args, "|"), "devcontainer.config_file="+config) {
				t.Fatalf("selected config missing from environment identity: %q", observed.Args)
			}

			build := observed.Config["build"].(map[string]any)

			if build["dockerfile"] != filepath.Join(command.Dir, "Containerfile") || build["context"] != command.Dir {
				t.Fatalf("build inputs were moved: %v", build)
			}

			var ordered, support string

			for reference, metadata := range observed.Metadata {
				if metadata["id"] == "project" && !reflect.DeepEqual(observed.Config["overrideFeatureInstallOrder"], []any{reference, "https://example.test/extra.tgz?version=1"}) {
					t.Fatalf("native project ordering lost: %v", observed.Config)
				}

				if metadata["id"] == "ordered" {
					ordered = reference
				} else if metadata["id"] == "support" {
					support = reference
				}
			}

			if ordered == "" || support == "" || !reflect.DeepEqual(observed.Metadata[ordered]["installsAfter"], []any{support, "https://example.test/profile.tgz"}) {
				t.Fatalf("local Feature roots/order lost: %v", observed.Metadata)
			}

			if !reflect.DeepEqual(observed.Metadata[ordered]["dependsOn"], map[string]any{"https://example.test/dependency.tgz": map[string]any{}}) {
				t.Fatalf("native dependency identity changed: %v", observed.Metadata[ordered])
			}

			features := observed.Config["features"].(map[string]any)

			for reference, options := range map[string]any{
				"https://example.test/project.tgz":         map[string]any{},
				"https://example.test/profile.tgz":         false,
				"https://example.test/extra.tgz?version=1": true,
				"opaque-native-reference":                  map[string]any{},
			} {
				if value, present := features[reference]; !present || !reflect.DeepEqual(value, options) {
					t.Fatalf("native Feature reference/options changed: %q: %v", reference, features)
				}
			}

			identities := map[string]bool{}

			for _, metadata := range observed.Metadata {
				identities[fmt.Sprint(metadata["id"])] = true
			}

			if len(features) != 8 || !identities["project"] || !identities["additional"] {
				t.Fatalf("local resource roots lost: %v %v", features, observed.Metadata)
			}

			for source, original := range sources {
				if data, err := os.ReadFile(source); err != nil || string(data) != original {
					t.Fatalf("source changed: %s", source)
				}
			}

			if operation != "up" {
				entries, err := os.ReadDir(temporary)

				if err != nil || len(entries) != 0 {
					t.Fatalf("temporary command state not released: %v %v", entries, err)
				}
			}
		})
	}
}

func forwardingBinary(t *testing.T) string {
	t.Helper()
	binary := filepath.Join(t.TempDir(), "devcorator")

	if output, err := exec.Command("go", "build", "-o", binary, ".").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, output)
	}

	return binary
}

func TestOverlayProfileNativeReferenceFailurePreservesStreamsAndStatus(t *testing.T) {
	binary := forwardingBinary(t)

	for _, operation := range []string{"build", "read-configuration"} {
		t.Run(operation, func(t *testing.T) {
			profile := t.TempDir()
			command, path := controlledCommand(t, binary, operation, "--overlay", profile,
				"--native-option=unchanged", "--additional-features", `{"https://example.test/not-an-archive":{}}`)
			project := `{"image":"example.test/project:1"}`
			config := filepath.Join(command.Dir, ".devcontainer.json")

			if err := os.WriteFile(config, []byte(project), 0600); err != nil {
				t.Fatal(err)
			}

			if err := os.WriteFile(filepath.Join(profile, "devcontainer.json"), []byte(`{"features":{}}`), 0600); err != nil {
				t.Fatal(err)
			}

			command.Env = append(command.Env, "ENDPOINT_EXIT=37", "ENDPOINT_STDOUT=native output\n")
			var stdout, stderr bytes.Buffer
			command.Stdout, command.Stderr = &stdout, &stderr
			err := command.Run()
			exit, ok := err.(*exec.ExitError)

			if !ok || exit.ExitCode() != 37 || stdout.String() != "native output\n" || !strings.HasSuffix(stderr.String(), "native diagnostics\n") {
				t.Fatalf("delegated failure changed: %v stdout=%q stderr=%q", err, &stdout, &stderr)
			}

			observed := observe(t, path)

			if _, present := observed.Config["features"].(map[string]any)["https://example.test/not-an-archive"]; !present || !strings.Contains(strings.Join(observed.Args, "|"), "--native-option=unchanged") {
				t.Fatalf("native consumer did not receive original reference/argument: %+v", observed)
			}
		})
	}
}

func controlledCommand(t *testing.T, binary string, args ...string) (*exec.Cmd, string) {
	t.Helper()
	bin, home, workspace := t.TempDir(), t.TempDir(), t.TempDir()
	endpoint, err := os.Executable()

	if err != nil {
		t.Fatal(err)
	}

	if err := os.Symlink(endpoint, filepath.Join(bin, "devcontainer")); err != nil {
		t.Fatal(err)
	}

	observation := filepath.Join(t.TempDir(), "observation.json")
	command := exec.Command(binary, args...)
	command.Dir = workspace
	// Controlled endpoints have no background work at exit. Keep race detection enabled
	// without paying its default one-second exit delay on every native/engine probe.
	command.Env = []string{"PATH=" + bin, "HOME=" + home, "XDG_CONFIG_HOME=" + home, "DEVCORATOR_PROCESS_ENDPOINT=1", "OBSERVATION=" + observation, "GORACE=atexit_sleep_ms=0", "TMPDIR=" + t.TempDir()}
	return command, observation
}

func observe(t *testing.T, path string) processObservation {
	t.Helper()
	data, err := os.ReadFile(path)

	if err != nil {
		t.Fatal(err)
	}

	var result processObservation

	if err := json.Unmarshal(data, &result); err != nil {
		t.Fatal(err)
	}

	return result
}

func TestCompleteForwardingSurface(t *testing.T) {
	binary := forwardingBinary(t)

	for _, family := range []string{"exec", "set-up", "run-user-commands", "outdated", "upgrade", "features", "templates", "future-native-command"} {
		t.Run(family, func(t *testing.T) {
			args := []string{family, "--native-option=space and 'quotes'", "--", "child", "--profile", "opaque", "--auth-secret", "--help", ""}
			command, path := controlledCommand(t, binary, args...)

			if family == "exec" {
				installLifecycleRuntime(t, command, []runtimeSubject{subject("selected", command.Dir, command.Dir+"/config.json", "running")})
			}

			command.Env = append(command.Env, "ENDPOINT_EXIT=37")
			var stdout, stderr bytes.Buffer
			command.Stdout, command.Stderr = &stdout, &stderr
			err := command.Run()
			exit, ok := err.(*exec.ExitError)

			if !ok || exit.ExitCode() != 37 || stdout.String() != "{\"outcome\":\"success\",\"containerId\":\"controlled-container\"}\n" || stderr.String() != "native diagnostics\n" {
				t.Fatalf("native streams/status changed: %v stdout=%q stderr=%q", err, stdout.String(), stderr.String())
			}

			observed := observe(t, path)
			expected := args

			if family != "features" && family != "templates" && family != "outdated" && family != "future-native-command" {
				defaults := []string{family, "--docker-path", "podman"}

				if family != "set-up" {
					defaults = append(defaults, "--docker-compose-path", "podman-compose")
				}

				expected = append(defaults, args[1:]...)
			}

			if family == "exec" {
				expected = append([]string{"exec", "--docker-path", "podman", "--docker-compose-path", "podman-compose", "--container-id", "selected"}, args[1:]...)
			}

			if !reflect.DeepEqual(observed.Args, expected) || observed.Cwd != command.Dir {
				t.Fatalf("argv/cwd changed: %+v want %q at %s", observed, expected, command.Dir)
			}
		})
	}
}

func TestExecChildArgumentsAreOpaque(t *testing.T) {
	binary := forwardingBinary(t)

	for _, options := range [][]string{
		{"--remote-env", "VALUE=with spaces", "--container-id=selected"},
		{"--mount-workspace-git-root", "false"},
		{"--mount-workspace-git-root=true"},
		{"--"},
	} {
		args := append([]string{"exec"}, options...)
		args = append(args, "printf", "--profile", "--docker-path", "--help", "--auth-secret", "value")
		command, path := controlledCommand(t, binary, args...)
		installLifecycleRuntime(t, command, []runtimeSubject{subject("selected", command.Dir, command.Dir+"/config.json", "running")})

		if output, err := command.CombinedOutput(); err != nil {
			t.Fatalf("exec: %v %s", err, output)
		}

		nativeOptions := append([]string{}, options...)

		if len(nativeOptions) > 0 && strings.HasPrefix(nativeOptions[len(nativeOptions)-1], "--container-id=") {
			nativeOptions = nativeOptions[:len(nativeOptions)-1]
		}

		expected := append([]string{"exec", "--docker-path", "podman", "--docker-compose-path", "podman-compose", "--container-id", "selected"}, nativeOptions...)
		expected = append(expected, "printf", "--profile", "--docker-path", "--help", "--auth-secret", "value")

		if observed := observe(t, path); !reflect.DeepEqual(observed.Args, expected) {
			t.Fatalf("consumed child arguments: %q", observed.Args)
		}
	}
}

func TestForwardedSignals(t *testing.T) {
	for _, operation := range []string{"features", "exec", "up", "profile up"} {
		t.Run(operation, func(t *testing.T) { forwardedSignal(t, operation) })
	}
}

func forwardedSignal(t *testing.T, operation string) {
	binary := forwardingBinary(t)
	command, _ := controlledCommand(t, binary, operation, "info", "example.test/features/proof:1")

	if operation == "exec" {
		installLifecycleRuntime(t, command, []runtimeSubject{subject("selected", command.Dir, command.Dir+"/config.json", "running")})
	}

	if operation == "up" {
		command, _ = controlledCommand(t, binary, operation)
	} else if operation == "profile up" {
		var state string
		command, _, state = controlledUp(t, binary, "--overlay", "./profile")
		data, _ := json.Marshal(engineScenario{})

		if err := os.WriteFile(state, data, 0600); err != nil {
			t.Fatal(err)
		}
	}

	assertForwardedSignal(t, command)
}

func assertForwardedSignal(t *testing.T, command *exec.Cmd) {
	t.Helper()
	ready := filepath.Join(t.TempDir(), "ready")
	command.Env = append(command.Env, "ENDPOINT_SIGNAL=1", "READY="+ready)

	if err := command.Start(); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = command.Process.Kill() })
	deadline := time.Now().Add(5 * time.Second)

	for {
		if _, err := os.Stat(ready); err == nil {
			break
		}

		if time.Now().After(deadline) {
			t.Fatal("endpoint did not become ready")
		}

		time.Sleep(10 * time.Millisecond)
	}

	if err := command.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}

	done := make(chan error, 1)
	go func() { done <- command.Wait() }()

	select {
	case err := <-done:
		exit, ok := err.(*exec.ExitError)

		if !ok || exit.Sys().(syscall.WaitStatus).Signal() != syscall.SIGTERM {
			t.Fatalf("signal status not preserved: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("wrapper did not propagate signal")
	}
}

func TestFeatureNormalizationAndProjectPrecedence(t *testing.T) {
	binary := forwardingBinary(t)

	for _, shared := range []string{"example.test/features/shared:1", "https://example.test/shared.tgz"} {
		for _, operation := range []string{"build", "read-configuration"} {
			for _, conflicting := range []bool{false, true} {
				t.Run(fmt.Sprint(shared, operation, conflicting), func(t *testing.T) {
					profile := t.TempDir()
					fragment := fmt.Sprintf(`{"name":"selected","features":{%q:{"mode":"additional"}}}`, shared)

					if err := os.WriteFile(filepath.Join(profile, "devcontainer.json"), []byte(fragment), 0600); err != nil {
						t.Fatal(err)
					}

					input := fmt.Sprintf(`{%q:{"mode":"additional"},"example.test/features/other:2":true}`, shared)

					if conflicting {
						input = fmt.Sprintf(`{%q:{"mode":"conflict"}}`, shared)
					}

					command, path := controlledCommand(t, binary, operation, "--config", "./.devcontainer.json", "--overlay", profile, "--additional-features", input, "--additional-features={\"example.test/features/other:2\":true}")
					config := filepath.Join(command.Dir, ".devcontainer.json")
					project := fmt.Sprintf(`{"image":"example.test/image:1","features":{%q:{"mode":"project"}}}`, shared)

					if err := os.WriteFile(config, []byte(project), 0600); err != nil {
						t.Fatal(err)
					}

					var stdout, stderr bytes.Buffer
					command.Stdout, command.Stderr = &stdout, &stderr
					err := command.Run()

					if conflicting {
						if err == nil || !strings.Contains(stderr.String(), "conflicting additional") {
							t.Fatalf("ambiguous additional set accepted: %v %s", err, &stderr)
						}

						if _, err := os.Stat(path); !os.IsNotExist(err) {
							t.Fatal("conflict delegated effects")
						}

						return
					}

					if err != nil || !strings.Contains(stderr.String(), "Warning: project options win") || strings.Contains(stderr.String(), "\x1b") || strings.Contains(stdout.String(), "Warning") {
						t.Fatalf("precedence diagnostic: %v stdout=%s stderr=%s", err, &stdout, &stderr)
					}

					observed := observe(t, path)
					count := 0

					for index, argument := range observed.Args {
						if argument == "--additional-features" {
							count++
							var features map[string]any

							if err := json.Unmarshal([]byte(observed.Args[index+1]), &features); err != nil || len(features) != 2 || features[shared].(map[string]any)["mode"] != "project" {
								t.Fatalf("incorrect normalized Features: %s", observed.Args[index+1])
							}
						}
					}

					if count != 1 {
						t.Fatalf("upstream received %d additional flags: %q", count, observed.Args)
					}

					if data, err := os.ReadFile(config); err != nil || string(data) != project {
						t.Fatal("project source changed")
					}
				})
			}
		}
	}
}
