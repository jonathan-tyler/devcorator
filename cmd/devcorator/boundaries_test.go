package main_test

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestExecOptionBoundariesPreserveOpaqueChild(t *testing.T) {
	binary := forwardingBinary(t)

	for _, options := range [][]string{
		{"--skip-feature-auto-mapping"},
		{"--mountWorkspaceGitRoot"},
		{"--mount-workspace-git-root=false"},
		{"--mount-workspace-git-root", "false"},
		{"--remote-env", "VALUE=with spaces", "--remote-env=--overlay=not-selected"},
		{"--allow-cross-origin-auth-host", "registry.test=auth.test"},
		{"--allow-cross-origin-auth-host=registry.test=auth.test"},
		{"--remote-env", "-1"},
		{"--"},
	} {
		t.Run(strings.Join(options, " "), func(t *testing.T) {
			args := append([]string{"exec"}, options...)
			args = append(args, "child", "--help", "--docker-path", "--auth-secret", "", "--", "false")
			command, path := controlledCommand(t, binary, args...)
			installLifecycleRuntime(t, command, []runtimeSubject{subject("selected", command.Dir, command.Dir+"/config.json", "running")})
			command.Env = append(command.Env, "ENDPOINT_EXIT=37")
			var stdout, stderr bytes.Buffer
			command.Stdout, command.Stderr = &stdout, &stderr
			err := command.Run()
			exit, ok := err.(*exec.ExitError)

			if !ok || exit.ExitCode() != 37 || stdout.String() != "{\"outcome\":\"success\",\"containerId\":\"controlled-container\"}\n" || stderr.String() != "native diagnostics\n" {
				t.Fatalf("child boundary/streams/status changed: %v stdout=%q stderr=%q", err, &stdout, &stderr)
			}

			want := append([]string{"exec", "--docker-path", "podman", "--docker-compose-path", "podman-compose", "--container-id", "selected"}, args[1:]...)

			if got := observe(t, path); !reflect.DeepEqual(got.Args, want) || got.Cwd != command.Dir {
				t.Fatalf("argv/cwd changed: %+v want %q", got, want)
			}
		})
	}
}

func TestOfflineExecHelpDistinguishesValuesFromChildren(t *testing.T) {
	binary := forwardingBinary(t)

	for _, test := range []struct {
		args []string
		help bool
	}{
		{[]string{"exec", "--remote-env", "child", "--help"}, true},
		{[]string{"exec", "--mount-workspace-git-root", "child", "--help"}, false},
		{[]string{"exec", "--mount-workspace-git-root", "false", "--help"}, true},
		{[]string{"exec", "--skip-feature-auto-mapping", "child", "--help"}, false},
		{[]string{"exec", "--allow-cross-origin-auth-host", "child", "--help"}, true},
		{[]string{"exec", "--", "child", "--help"}, false},
	} {
		t.Run(strings.Join(test.args, " "), func(t *testing.T) {
			command, _ := controlledCommand(t, binary, test.args...)
			command.Env = []string{"PATH=" + t.TempDir(), "HOME=" + t.TempDir(), "XDG_CONFIG_HOME=" + t.TempDir()}
			var stdout, stderr bytes.Buffer
			command.Stdout, command.Stderr = &stdout, &stderr
			err := command.Run()

			if test.help {
				if err != nil || !strings.Contains(stdout.String(), "Usage: devcorator exec") || stderr.Len() != 0 {
					t.Fatalf("offline wrapper help: %v stdout=%q stderr=%q", err, &stdout, &stderr)
				}
			} else if err == nil || stdout.Len() != 0 || !strings.Contains(stderr.String(), "Dev Container CLI admission: required") {
				t.Fatalf("child help did not reach native admission: %v stdout=%q stderr=%q", err, &stdout, &stderr)
			}
		})
	}
}

func TestNativeInvalidOptionsRemainDelegated(t *testing.T) {
	binary := forwardingBinary(t)

	for _, options := range [][]string{
		{"--no-no-mount-workspace-git-root", "false"},
		{"--no-mount-workspace-git-root", "child", "--native-option=value"},
		{"--mount-workspace-git-root=not-a-boolean"},
		{"--remote-env=invalid"},
		{"--future-native-option", "value"},
	} {
		args := append([]string{"exec"}, options...)
		args = append(args, "child", "--pick")
		command, path := controlledCommand(t, binary, args...)
		installLifecycleRuntime(t, command, []runtimeSubject{subject("selected", command.Dir, command.Dir+"/config.json", "running")})
		command.Env = append(command.Env, "ENDPOINT_EXIT=41", "ENDPOINT_STDOUT=native rejection\n")
		output, err := command.CombinedOutput()
		exit, ok := err.(*exec.ExitError)

		if !ok || exit.ExitCode() != 41 || string(output) != "native rejection\nnative diagnostics\n" {
			t.Fatalf("native failure replaced: %v %s", err, output)
		}

		want := append([]string{"exec", "--docker-path", "podman", "--docker-compose-path", "podman-compose", "--container-id", "selected"}, args[1:]...)

		if got := observe(t, path); !reflect.DeepEqual(got.Args, want) {
			t.Fatalf("native input changed: %q want %q", got.Args, want)
		}
	}

	// No endpoint observation is a distinct oracle from a native failure status.
	command, path := controlledCommand(t, binary, "build", "--overlay")

	if output, err := command.CombinedOutput(); err == nil || !strings.Contains(string(output), "--overlay requires a value") {
		t.Fatalf("missing wrapper value accepted: %v %s", err, output)
	}

	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("missing wrapper value reached native execution")
	}
}

func TestNativeEmptyPathValuesReachNative(t *testing.T) {
	binary := forwardingBinary(t)

	for _, test := range []struct {
		args []string
		want []string
	}{
		{[]string{"up", "--workspace-folder", ""}, []string{"up", "--docker-path", "podman", "--docker-compose-path", "podman-compose", "--workspace-folder", ""}},
		{[]string{"build", "--docker-path", ""}, []string{"build", "--docker-compose-path", "podman-compose", "--docker-path", ""}},
	} {
		t.Run(strings.Join(test.args, " "), func(t *testing.T) {
			command, path := controlledCommand(t, binary, test.args...)
			command.Env = append(command.Env, "ENDPOINT_EXIT=41", "ENDPOINT_STDOUT=native rejection\n")
			var stdout, stderr bytes.Buffer
			command.Stdout, command.Stderr = &stdout, &stderr
			err := command.Run()
			exit, ok := err.(*exec.ExitError)

			if !ok || exit.ExitCode() != 41 || stdout.String() != "native rejection\n" || stderr.String() != "native diagnostics\n" {
				t.Fatalf("native failure replaced: %v stdout=%q stderr=%q", err, &stdout, &stderr)
			}

			got := observe(t, path).Args
			want := test.want

			if test.args[0] == "up" {
				if len(got) < 3 || !filepath.IsAbs(got[2]) {
					t.Fatalf("native startup provider not supplied: %q", got)
				}

				// The invocation-specific provider is the only dynamic value.
				want = append([]string{"up", "--docker-path", got[2]}, want[3:]...)
			}

			if !reflect.DeepEqual(got, want) {
				t.Fatalf("native value changed: %q want %q", got, want)
			}
		})
	}
}

func TestLegacyProfileOptionIsNotAWrapperSelector(t *testing.T) {
	binary := forwardingBinary(t)
	command, observation := controlledCommand(t, binary, "read-configuration", "--profile", "./legacy")
	projectFile(t, command.Dir, ".devcontainer.json", `{"image":"ordinary-image"}`)
	projectFile(t, command.Dir, "legacy/devcontainer.json", `{"features":{"example.test/features/legacy:1":true}}`)
	command.Env = append(command.Env, "ENDPOINT_EXIT=41")
	output, err := command.CombinedOutput()
	exit, exited := err.(*exec.ExitError)

	if !exited || exit.ExitCode() != 41 || !strings.Contains(string(output), "native diagnostics") {
		t.Fatalf("legacy option was not delegated: %v %s", err, output)
	}

	want := []string{"read-configuration", "--docker-path", "podman", "--docker-compose-path", "podman-compose", "--profile", "./legacy"}
	got := observe(t, observation)

	if !slices.Equal(got.Args, want) || len(got.Features) != 0 {
		t.Fatalf("legacy option was interpreted by the wrapper: %+v", got)
	}
}

func TestNativeSelectorValuesAndGenuineOverlayProfileEffects(t *testing.T) {
	binary := forwardingBinary(t)

	for _, selected := range []bool{false, true} {
		t.Run(map[bool]string{false: "native values only", true: "genuine selector"}[selected], func(t *testing.T) {
			args := []string{"read-configuration", "--user-data-folder=--overlay=not-selected", "--remote-env=--additional-features=not-json"}
			profile := t.TempDir()

			if selected {
				args = append(args, "--overlay", profile)
			}

			command, path := controlledCommand(t, binary, args...)
			project := []byte(`{"image":"example.test/image:1","features":{}}`)
			fragment := []byte(`{"features":{"example.test/features/selected:1":{}}}`)

			if err := os.WriteFile(filepath.Join(command.Dir, ".devcontainer.json"), project, 0600); err != nil {
				t.Fatal(err)
			}

			if err := os.WriteFile(filepath.Join(profile, "devcontainer.json"), fragment, 0600); err != nil {
				t.Fatal(err)
			}

			if output, err := command.CombinedOutput(); err != nil {
				t.Fatalf("selector boundary: %v %s", err, output)
			}

			got := observe(t, path)

			for _, value := range args[1:3] {
				if !slices.Contains(got.Args, value) {
					t.Fatalf("native selector-looking value lost: %q", got.Args)
				}
			}

			if slices.Contains(got.Args, "--overlay") {
				t.Fatalf("genuine selector was not extracted: %q", got.Args)
			}

			if selected {
				features, ok := got.Config["features"].(map[string]any)

				if !ok || features["example.test/features/selected:1"] == nil {
					t.Fatalf("profile did not affect effective configuration: %+v", got)
				}
			} else {
				want := append([]string{"read-configuration", "--docker-path", "podman", "--docker-compose-path", "podman-compose"}, args[1:]...)

				if !reflect.DeepEqual(got.Args, want) {
					t.Fatalf("native-only argv changed: %q want %q", got.Args, want)
				}
			}
		})
	}
}
