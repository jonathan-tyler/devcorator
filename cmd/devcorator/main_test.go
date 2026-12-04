package main_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestRegistryIgnoresOverlayProfileSettingsAndCLIAdmission(t *testing.T) {
	binary := filepath.Join(t.TempDir(), "devcorator")

	if output, err := exec.Command("go", "build", "-o", binary, ".").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, output)
	}

	for _, version := range []string{"missing", "malformed", "0.90.0"} {
		t.Run(version, func(t *testing.T) {
			home, bin := t.TempDir(), t.TempDir()
			settings := filepath.Join(home, "devcorator")
			probe := filepath.Join(bin, "cli-was-called")

			if err := os.Mkdir(settings, 0700); err != nil {
				t.Fatal(err)
			}

			if err := os.WriteFile(filepath.Join(settings, "config.jsonc"), []byte(`{"authSecret":42}`), 0600); err != nil {
				t.Fatal(err)
			}

			if version != "missing" {
				script := "#!/bin/sh\n: > \"$CLI_PROBE_MARKER\"\nprintf '" + version + "\\n'\n"

				if err := os.WriteFile(filepath.Join(bin, "devcontainer"), []byte(script), 0700); err != nil {
					t.Fatal(err)
				}
			}

			for _, args := range [][]string{{"--help"}, {"up", "--help"}, {"registry", "--help"}, {"registry", "status"}} {
				command := exec.Command(binary, args...)
				command.Env = []string{"PATH=" + bin, "HOME=" + home, "XDG_CONFIG_HOME=" + home, "CLI_PROBE_MARKER=" + probe}
				output, err := command.CombinedOutput()

				if args[len(args)-1] == "status" {
					exit, ok := err.(*exec.ExitError)

					if !ok || exit.ExitCode() != 1 || !strings.Contains(string(output), "podman") {
						t.Fatalf("registry did not reach independent engine boundary: %v %s", err, output)
					}
				} else if err != nil || !strings.Contains(string(output), "Usage") {
					t.Fatalf("help: %v %s", err, output)
				}

				if strings.Contains(string(output), "authSecret") || strings.Contains(string(output), "CLI admission") {
					t.Fatalf("profile policy leaked into %v: %s", args, output)
				}

				if _, err := os.Stat(probe); !os.IsNotExist(err) {
					t.Fatalf("%v unexpectedly invoked the CLI: %v", args, err)
				}
			}
		})
	}
}

func TestHelpProcess(t *testing.T) {
	binary := filepath.Join(t.TempDir(), "devcorator")
	build := exec.Command("go", "build", "-o", binary, ".")

	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, output)
	}

	for _, args := range [][]string{nil, {"-h"}, {"--help"}, {"registry", "--help"}} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			command := exec.Command(binary, args...)
			// No external programs or usable engine endpoint are available to help.
			command.Env = []string{"PATH=/nonexistent", "HOME=" + t.TempDir(), "CONTAINER_HOST=unix:///nonexistent"}
			output, err := command.CombinedOutput()

			if err != nil {
				t.Fatalf("help: %v\n%s", err, output)
			}

			for _, meaning := range []string{"Usage:", "registry", "Podman"} {
				if !strings.Contains(string(output), meaning) {
					t.Errorf("help missing %q: %s", meaning, output)
				}
			}
		})
	}
}

func TestOverlayProfileHelpScope(t *testing.T) {
	binary := forwardingBinary(t)

	for _, scenario := range []struct {
		args         []string
		wantSelector bool
	}{
		{[]string{"--help"}, true},
		{[]string{"up", "--help"}, true},
		{[]string{"build", "--help"}, true},
		{[]string{"read-configuration", "--help"}, true},
		{[]string{"exec", "--help"}, false},
		{[]string{"run", "--help"}, true},
	} {
		command := exec.Command(binary, scenario.args...)
		command.Env = []string{"PATH=/nonexistent", "HOME=" + t.TempDir()}
		output, err := command.CombinedOutput()
		help := string(output)

		if err != nil || strings.Contains(help, "--overlay DIR") != scenario.wantSelector || strings.Contains(help, "--profile") {
			t.Fatalf("help for %q: %v\n%s", scenario.args, err, help)
		}
	}
}

func TestRegistryArgumentsWithoutExternalTools(t *testing.T) {
	binary := filepath.Join(t.TempDir(), "devcorator")
	build := exec.Command("go", "build", "-o", binary, ".")

	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, output)
	}

	for _, scenario := range []struct {
		args    []string
		meaning string
	}{
		{[]string{"registry", "publish"}, "unsupported registry action"},
		{[]string{"registry", "--help", "extra"}, "extra arguments"},
		{[]string{"registry", "start", "--port", "0"}, "port"},
		{[]string{"registry", "start", "--port", "65536"}, "port"},
		{[]string{"registry", "start", "--port", "abc"}, "invalid value"},
		{[]string{"registry", "stop", "--container-name", "../foreign"}, "container-name"},
		{[]string{"registry", "status", "--data-volume", ""}, "data-volume"},
		{[]string{"registry", "build", "--unknown"}, "flag provided but not defined"},
		{[]string{"registry", "start", "extra"}, "positional"},
	} {
		command := exec.Command(binary, scenario.args...)
		command.Env = []string{"PATH=/nonexistent", "HOME=" + t.TempDir()}
		output, err := command.CombinedOutput()
		exit, ok := err.(*exec.ExitError)

		if !ok || exit.ExitCode() != 2 || !strings.Contains(string(output), scenario.meaning) {
			t.Errorf("%v: expected usage error about %s, got %v: %s", scenario.args, scenario.meaning, err, output)
		}
	}
}

func TestUnsupportedArguments(t *testing.T) {
	binary := filepath.Join(t.TempDir(), "devcorator")
	build := exec.Command("go", "build", "-o", binary, ".")

	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, output)
	}

	for _, args := range [][]string{{"--help", "extra"}, {"-h", "--help"}} {
		command := exec.Command(binary, args...)
		output, err := command.CombinedOutput()
		exit, ok := err.(*exec.ExitError)

		if !ok || exit.ExitCode() != 2 || !strings.Contains(string(output), "unsupported arguments") {
			t.Errorf("%v: expected usage error, got %v: %s", args, err, output)
		}
	}
}
