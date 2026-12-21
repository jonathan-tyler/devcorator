package main_test

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jonathan-tyler/devcorator/components/overlayprofiles"
)

func TestPodmanStartEventSubscription(t *testing.T) {
	binary := forwardingBinary(t)
	start := []string{"events", "--format", "json", "--filter", "event=start", "--filter", "label=owner=with space"}

	for _, scenario := range []struct {
		name, operation, settings, query, engine string
		arguments                                []string
		want                                     []string
		replay                                   bool
		overlay                                  bool
	}{
		{name: "omitted", operation: "up", query: "start", engine: "podman", want: start, replay: true},
		{name: "explicit true for fresh launch", operation: "run", settings: `{/* enable */ "podmanStartEventReplay":true,}`, query: "start", engine: "podman", want: start, replay: true},
		{name: "staged fresh launch", operation: "run", query: "start", engine: "podman", want: start, replay: true, overlay: true},
		{name: "disabled for fresh launch", operation: "run", settings: `{"podmanStartEventReplay":false}`, query: "start", engine: "podman", want: start},
		{name: "explicit provider", operation: "run", arguments: []string{"--docker-path", "custom"}, query: "start", engine: "custom", want: start},
		{name: "configured provider", operation: "up", settings: `{"dockerPath":"custom"}`, query: "start", engine: "custom", want: start},
		{name: "explicit since", operation: "up", query: "since", engine: "podman", want: []string{"events", "--filter=event=start", "--since", "2020-01-01T00:00:00Z"}},
		{name: "explicit until", operation: "up", query: "until", engine: "podman", want: []string{"events", "-f", "event=start", "--until=2020-01-01T00:00:00Z"}},
		{name: "non-streaming query", operation: "up", query: "history", engine: "podman", want: []string{"events", "--filter", "event=start", "--stream=false"}},
		{name: "other filter and option-like format", operation: "up", query: "other", engine: "podman", want: []string{"events", "--filter", "label=event=start", "--format", "--filter=event=start"}},
		{name: "reject null", operation: "run", settings: `{"podmanStartEventReplay":null}`},
		{name: "reject string", operation: "up", settings: `{"podmanStartEventReplay":"false"}`},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			workspace, bin, home := t.TempDir(), t.TempDir(), t.TempDir()
			projectFile(t, workspace, ".devcontainer.json", `{"image":"synthetic"}`)

			if scenario.settings != "" {
				projectFile(t, home, "devcorator/config.jsonc", scenario.settings)
			}

			for name, script := range map[string]string{"devcontainer": "event-cli.sh", "podman": "event-engine.sh", "custom": "event-engine.sh"} {
				data, err := os.ReadFile(filepath.Join("testdata", script))

				if err != nil {
					t.Fatal(err)
				}

				if err := os.WriteFile(filepath.Join(bin, name), data, 0700); err != nil {
					t.Fatal(err)
				}
			}

			subscription := filepath.Join(home, "subscription")
			args := append([]string{scenario.operation}, scenario.arguments...)

			if scenario.overlay {
				projectFile(t, workspace, "overlay/devcontainer.json", `{"features":{}}`)
				args = append(args, "--overlay", "overlay")
			}

			if scenario.operation == "run" {
				args = append(args, "--rm", "--", "unexpected")
			}

			command := exec.Command(binary, args...)
			command.Dir = workspace
			command.Env = []string{"PATH=" + bin, "HOME=" + home, "XDG_CONFIG_HOME=" + home,
				"QUERY=" + scenario.query, "SUBSCRIPTION=" + subscription, "TEST_CLI_VERSION=" + overlayprofiles.SupportedDevContainerCLI()}

			var stdout, stderr bytes.Buffer
			command.Stdout, command.Stderr = &stdout, &stderr

			before := time.Now().Truncate(time.Second)
			err := command.Run()
			data, readErr := os.ReadFile(subscription)

			if scenario.query == "" {
				if err == nil || !strings.Contains(stderr.String(), "podmanStartEventReplay must be a boolean") || !os.IsNotExist(readErr) {
					t.Fatalf("invalid settings delegated work: %v, %v, %q", err, readErr, &stderr)
				}

				return
			}

			var exit *exec.ExitError

			if !errors.As(err, &exit) || exit.ExitCode() != 27 || stderr.String() != "native stderr\n" || readErr != nil {
				t.Fatalf("native status, diagnostics or subscription changed: %v, %v, %q", err, readErr, &stderr)
			}

			if scenario.operation == "up" && stdout.String() != "native stdout\n" {
				t.Fatalf("native stdout changed: %q", &stdout)
			}

			got := strings.Split(strings.TrimSuffix(string(data), "\x00"), "\x00")

			if scenario.replay {
				if len(got) < 4 || got[2] != "--since" {
					t.Fatalf("missing replay bound: %q", got)
				}

				bound, err := time.Parse(time.RFC3339Nano, got[3])

				if err != nil || bound.Before(before) || bound.After(time.Now()) {
					t.Fatalf("bound is not from this launch: %q (%v)", got[3], err)
				}

				got = slices.Delete(got, 2, 4)
			}

			if want := append([]string{scenario.engine}, scenario.want...); !slices.Equal(got, want) {
				t.Fatalf("native argv = %q, want %q", got, want)
			}
		})
	}
}
