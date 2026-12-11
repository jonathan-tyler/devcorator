package nativecli_test

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/jonathan-tyler/devcorator/tests/internal/labtest"
)

type nativeOptions struct {
	*labtest.Lab
	binary  string
	native  string
	project string
	image   string
}

// TestNativeOptions is independent of the registry/Feature installation campaign. Every
// comparison executes the admitted installed CLI, including when the parser rejects input.
func TestNativeOptions(t *testing.T) {
	l := labtest.Open(t, filepath.Join(os.Getenv("FEATURE_OUTPUT"), "native-options"), os.Getenv("FEATURE_OWNER"))
	labtest.Must(t, os.Mkdir(l.Dir, 0700))
	l.ProtectRepository()

	for _, name := range []string{"settings", "docker", "tmp", "bin"} {
		labtest.Must(t, os.Mkdir(l.Path(name), 0700))
	}

	l.Setenv("XDG_CONFIG_HOME", l.Path("settings"))
	l.Setenv("DOCKER_CONFIG", l.Path("docker"))
	l.Setenv("REGISTRY_AUTH_FILE", l.Path("registry-auth.json"))
	l.Setenv("TMPDIR", l.Path("tmp"))
	l.Setenv("NO_COLOR", "1")
	l.Setenv("BASH_ENV", "")
	l.Write("registry-auth.json", []byte("{}\n"), 0600)

	native := l.CheckCLIVersion()
	l.Run("engine-version", "podman", "version")
	l.Equal(strings.TrimSpace(l.Run("rootless", "podman", "info", "--format", "{{.Host.Security.Rootless}}")), "true")
	image := "localhost/" + strings.ToLower(l.Owner) + "-options:latest"

	l.RequireAbsent("image", image)
	l.Run("fixture-image", "podman", "build", "--jobs=1", "--memory=512m", "--tag", image, "tests/profile-runtime/fixture")
	t.Cleanup(func() { l.Cleanup("podman", "image", "untag", image, image) })

	c := &nativeOptions{Lab: l, native: native, binary: l.Binary(os.Getenv("NATIVE_CHECK_BINARY")), project: l.Path("project with spaces"), image: image}
	observer, err := os.ReadFile(filepath.Join(l.Repo, "tests/native-cli/fixture/observe-native.sh"))

	labtest.Must(t, err)
	l.Write("bin/devcontainer", observer, 0700)
	l.Setenv("PATH", l.Path("bin")+":"+os.Getenv("PATH"))
	l.Setenv("ACTUAL_NATIVE_CLI", native)
	l.JSON("project with spaces/.devcontainer/devcontainer.json", map[string]any{
		"name": "Native option proof", "image": image,
		"workspaceFolder": c.project, "workspaceMount": "source=" + c.project + ",target=" + c.project + ",type=bind",
		"containerUser": "nonroot", "remoteUser": "nonroot", "updateRemoteUserUID": false, "userEnvProbe": "none",
		"runArgs": []string{"--name=" + l.Owner + "-options", "--label=devcorator.native-options=" + l.Owner,
			"--cpus=1", "--memory=512m", "--pids-limit=128", "--security-opt=no-new-privileges", "--security-opt=label=disable"},
		"features": map[string]any{},
	})

	l.JSON("project with spaces/.devcontainer/devcontainer-lock.json", map[string]any{"features": map[string]any{}})
	l.JSON("profile/devcontainer.json", map[string]any{"name": "Explicit empty profile", "features": map[string]any{}})
	before := l.Snapshot(c.project, l.Path("profile"))

	t.Cleanup(func() {
		l.Equal(l.Snapshot(c.project, l.Path("profile")), before)
		l.JSON("sources-after.json", l.Snapshot(c.project, l.Path("profile")))
	})

	l.JSON("sources-before.json", before)
	t.Run("ReadConfiguration", c.readConfiguration)
	t.Run("CommandForms", c.commandForms)
	t.Run("WrapperSelectors", c.wrapperSelectors)
	t.Run("DockerArgs", c.dockerArgs)
	t.Run("FailedUp", c.failedUp)
	t.Run("Exec", c.exec)
}

func (c *nativeOptions) base(command string) []string {
	workspace := relative(c.T, c.Repo, c.project)
	return []string{command, "--workspace-folder", workspace, "--docker-path", "podman", "--docker-compose-path", "/usr/bin/false"}
}

type nativeOutcome struct {
	Stdout string
	Stderr string
	Code   int
}

// Native text logs include UTC timestamps or elapsed milliseconds. Build paths also contain
// a generated timestamp. JSON stdout, diagnostics, order, values and status remain exact.
var nativeElapsed = regexp.MustCompile(`\[(?:[0-9]+ ms|[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9:.]+Z)\]`)

var nativeBuildTimestamp = regexp.MustCompile(`(/container-features/[0-9]+\.[0-9]+\.[0-9]+-)[0-9]+/`)

// The CLI buffers engine progress; either stream may flush a build line without a timestamp.
var buildCacheHit = regexp.MustCompile(`(?m)^(?:\[elapsed ms\] )?--> Using cache [a-f0-9]+\n`)

var buildLogPrefix = regexp.MustCompile(`(?m)^\[elapsed ms\] `)

func (c *nativeOptions) outcome(name, program string, args []string) nativeOutcome {
	c.T.Helper()

	out, log, err := c.Command(labtest.Context(), name, program, args...)
	code := 0

	if err != nil {
		var exit *exec.ExitError

		if !errors.As(err, &exit) {
			c.T.Fatal(err)
		}

		code = exit.ExitCode()
	}

	log = nativeElapsed.ReplaceAllString(log, "[elapsed ms]")

	if len(args) > 0 && args[0] == "build" {
		log = nativeBuildTimestamp.ReplaceAllString(log, "${1}generated/")
		log = buildCacheHit.ReplaceAllString(log, "")
		log = buildLogPrefix.ReplaceAllString(log, "")
	}

	return nativeOutcome{out, log, code}
}

func (c *nativeOptions) compare(t *testing.T, name string, args []string, code int, diagnostic string) {
	t.Helper()

	c.compareDelegated(t, name, args, args, code, diagnostic)
}

func (c *nativeOptions) compareDelegated(t *testing.T, name string, args, delegated []string, code int, diagnostic string) {
	t.Helper()

	child := *c
	child.Lab = c.With(t)
	direct := child.outcome(name+"-direct", c.native, args)
	child.Setenv("NATIVE_ARGV", child.Path(name+"-wrapped.argv"))
	wrapped := child.outcome(name+"-wrapped", c.binary, args)
	child.Equal(direct.Code, code)
	child.Equal(wrapped, direct)

	observed := strings.Split(strings.TrimSuffix(string(child.Read(name+"-wrapped.argv")), "\x00"), "\x00")
	child.Equal(observed, delegated)

	if diagnostic != "" {
		child.Contains(direct.Stderr, diagnostic)
	}

	child.JSON(name+"-comparison.json", map[string]any{"args": args, "expectedNativeArgs": delegated, "observedNativeArgs": observed,
		"direct": direct, "wrapped": wrapped, "expectedCode": code, "diagnostic": diagnostic})
}

func (c *nativeOptions) readConfiguration(t *testing.T) {
	cases := []struct {
		name       string
		options    []string
		code       int
		diagnostic string
	}{
		{"plain", nil, 0, ""},
		{"bare-booleans", []string{"--mount-workspace-git-root", "--include-merged-configuration", "--oci-auth-hardening"}, 0, ""},
		{"inline-false", []string{"--mount-workspace-git-root=false", "--include-features-configuration=false"}, 0, ""},
		{"separate-false", []string{"--mount-workspace-git-root", "false", "--include-features-configuration", "false"}, 0, ""},
		{"camel-alias", []string{"--mountWorkspaceGitRoot", "false", "--includeMergedConfiguration", "false"}, 0, ""},
		{"scalar-inline", []string{"--log-level=info", "--terminal-columns=-2", "--terminal-rows=24"}, 0, ""},
		{"scalar-separate", []string{"--log-level", "info", "--terminal-columns", "-2", "--terminal-rows", "24"}, 0, ""},
		{"array-nargs", []string{"--oci-auth-hardening", "--allow-cross-origin-auth-host", "example.test=auth.example.test", "--include-merged-configuration"}, 0, ""},
		{"existing-separator", []string{"--", "--profile=not-selected", "--additional-features=not-json"}, 0, ""},
		{"invalid-choice-selector", []string{"--log-level=--profile=not-selected"}, 1, "Invalid values:"},
		{"invalid-unknown", []string{"--not-a-native-option"}, 1, "Unknown argument"},
		{"invalid-negation", []string{"--no-mount-workspace-git-root"}, 1, "Unknown argument"},
		{"invalid-recursive-negation", []string{"--no-no-mount-workspace-git-root"}, 1, "Unknown argument"},
		{"missing-scalar-native-default", []string{"--log-level"}, 0, ""},
		{"invalid-missing-nargs", []string{"--oci-auth-hardening", "--allow-cross-origin-auth-host"}, 1, "Not enough arguments"},
		{"boolean-native-coercion", []string{"--mount-workspace-git-root=not-a-boolean"}, 0, ""},
	}

	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			c.compare(t, "read-"+test.name, append(c.base("read-configuration"), test.options...), test.code, test.diagnostic)
		})
	}
}

func (c *nativeOptions) commandForms(t *testing.T) {
	for _, command := range []string{"up", "build", "read-configuration", "run-user-commands", "upgrade"} {
		t.Run(command, func(t *testing.T) {
			args := append(c.base(command), "--not-a-native-option")

			c.compare(t, "form-"+command, args, 1, "Unknown argument")
		})
	}

	c.compare(t, "form-set-up", []string{"set-up", "--docker-path", "podman", "--container-id", "not-a-target", "--not-a-native-option"}, 1, "Unknown argument")
	c.compare(t, "form-outdated", []string{"outdated", "--workspace-folder", c.project, "--not-a-native-option"}, 1, "Unknown argument")
	c.compare(t, "form-features", []string{"features", "package", c.project, "--not-a-native-option"}, 1, "Unknown argument")
	c.compare(t, "form-templates", []string{"templates", "apply", "--template-id", "example.test/not-used:1", "--not-a-native-option"}, 1, "Unknown argument")
	// Image-only configuration keeps the generated build free of customization/cache differences.
	c.JSON("build configuration/devcontainer.json", map[string]any{"image": c.image})
	c.compare(t, "build-image", append(c.base("build"), "--config", c.Path("build configuration/devcontainer.json"), "--no-cache=false", "--buildkit=never", "--no-lockfile"), 0, "")
	c.JSON("package source/devcontainer-feature.json", map[string]any{"id": "marker", "version": "1.0.0", "name": "Synthetic marker"})
	c.Write("package source/install.sh", []byte("#!/bin/sh\nexit 0\n"), 0700)
	c.compare(t, "feature-package", []string{"features", "package", c.Path("package source"), "-o", c.Path("packages"), "--force-clean-output-folder"}, 0, "")
}

func (c *nativeOptions) wrapperSelectors(t *testing.T) {
	child := *c
	child.Lab = c.With(t)
	child.Setenv("NATIVE_ARGV", child.Path("selected.argv"))
	args := append(c.base("read-configuration"), "--overlay", c.Path("profile"), "--additional-features", "{}", "--additional-features={}")
	selected := child.outcome("selected", c.binary, args)

	child.Equal(selected.Code, 0)
	child.Contains(selected.Stdout, `"features":{}`)
	child.Equal(strings.Contains(selected.Stderr, "Select project configuration"), false)

	observed := strings.Split(strings.TrimSuffix(string(child.Read("selected.argv")), "\x00"), "\x00")
	joined := strings.Join(observed, "\n")

	child.Equal(strings.Contains(joined, "--overlay"), false)
	child.Equal(strings.Count(joined, "--additional-features"), 1)
	child.Contains(joined, "--additional-features\n{}")
	child.Equal(strings.Contains(joined, c.Path("profile")), false)
	child.JSON("selected-comparison.json", map[string]any{"input": args, "observedNativeArgs": observed, "outcome": selected})
}

func (c *nativeOptions) dockerArgs(t *testing.T) {
	child := *c
	child.Lab = c.With(t)
	ownerLabel := "devcorator.native-options"
	claims := child.OwnFixture(ownerLabel)
	child.RequireAbsent("container", c.Owner+"-options")

	workspace := c.project
	provider := c.Path("bin/observe-podman")

	child.Copy(filepath.Join(c.Repo, "tests/native-cli/fixture/observe-podman.sh"), provider)
	labtest.Must(t, os.Chmod(provider, 0700))
	global := []string{"--log-level=warn", "--log-level=error"}
	args := []string{"up", "--workspace-folder", workspace,
		"--config", filepath.Join(workspace, ".devcontainer/devcontainer.json"),
		"--docker-path", provider, "--docker-compose-path", "/usr/bin/false",
		"--id-label", ownerLabel + "=" + c.Owner, "--no-lockfile",
		"--docker-arg=" + global[0], "--docker-arg=" + global[1]}

	if child.ExpectedCLIVersion() == "0.90.0" {
		child.compare(t, "docker-args-unsupported", args, 1, "Unknown argument")
		return
	}

	for _, variant := range []struct{ name, executable, delegation string }{
		{"direct", c.native, "1"},
		{"wrapped", c.binary, ""},
	} {
		child.Setenv("NATIVE_CLI_DELEGATION", variant.delegation)
		child.Setenv("ENGINE_ARGV", c.Path("docker-args-"+variant.name+".argv"))
		child.Setenv("NATIVE_ARGV", c.Path("docker-args-wrapped-native.argv"))
		result := child.outcome("docker-args-"+variant.name, variant.executable, args)

		child.Equal(result.Code, 0)
		started := labtest.Decode[struct{ Outcome, ContainerID string }](t, []byte(result.Stdout))

		child.Equal(started.Outcome, "success")
		claims.TrackContainer(started.ContainerID)
		child.Target("docker-args-"+variant.name, started.ContainerID, c.project)
		trace := strings.Split(strings.TrimSuffix(string(c.Read("docker-args-"+variant.name+".argv")), "\x00\x00"), "\x00\x00")
		runSeen := false

		for _, invocation := range trace {
			argv := strings.Split(invocation, "\x00")

			if len(argv) <= len(global) {
				t.Fatalf("engine command missing after global args: %q", argv)
			}

			child.Equal(argv[:len(global)], global)
			runSeen = runSeen || argv[len(global)] == "run"
		}

		child.Equal(runSeen, true)
		child.Equal(claims.RemoveContainer(started.ContainerID), true)
	}

	observed := strings.Split(strings.TrimSuffix(string(child.Read("docker-args-wrapped-native.argv")), "\x00"), "\x00")

	child.Equal(observed, args)
}

func (c *nativeOptions) failedUp(t *testing.T) {
	child := *c
	child.Lab = c.With(t)
	child.Owner += "-failure"
	ownerLabel := "devcorator.native-options"
	fixture := child.OwnFixture(ownerLabel)
	project := child.Path("failure project")
	profile := child.Path("profile")
	config := filepath.Join(project, ".devcontainer/devcontainer.json")
	secret := child.Owner + "-auth"
	dummy := child.Path("dummy-auth.json")
	marker := "controlled native up failure"

	child.JSON("failure project/.devcontainer/devcontainer.json", map[string]any{
		"name": "Controlled native failure", "image": c.image,
		"containerUser": "nonroot", "remoteUser": "nonroot", "updateRemoteUserUID": false,
		"runArgs":           []string{"--name=" + child.Owner, "--label=" + ownerLabel + "=" + child.Owner},
		"initializeCommand": []string{"sh", "-c", "printf '%s\\n' \"$1\" >&2; exit 37", "failure", marker},
	})

	child.RequireAbsent("container", child.Owner)
	child.RequireAbsent("secret", secret)
	child.Write("dummy-auth.json", []byte("{}\n"), 0600)
	secretID := strings.TrimSpace(child.Run("failure-secret-create", "podman", "secret", "create", secret, dummy))

	t.Cleanup(func() {
		child.Equal(child.Cleanup("podman", "secret", "inspect", "--format", "{{.ID}} {{.Spec.Name}}", secret), secretID+" "+secret)
		child.Cleanup("podman", "secret", "rm", secretID)
		child.RequireAbsent("secret", secret)
		labtest.Must(t, os.Remove(dummy))
	})

	args := []string{"up", "--workspace-folder", project, "--config", config, "--docker-path", "podman",
		"--docker-compose-path", "/usr/bin/false", "--mount-workspace-git-root=false", "--no-lockfile"}

	type failure struct{ Outcome, Message, Description, ContainerID string }

	run := func(name, executable string, arguments []string) failure {
		result := child.outcome("failure-"+name, executable, arguments)
		child.Equal(result.Code, 1)
		child.Contains(result.Stderr, marker)
		observed := labtest.Decode[failure](t, []byte(result.Stdout))

		child.Equal(observed.Outcome, "error")
		child.Contains(observed.Message, marker)

		if observed.ContainerID != "" {
			fixture.TrackContainer(observed.ContainerID)
		}

		return observed
	}

	direct := run("direct", c.native, append(append([]string{}, args...), "--skip-post-create"))

	child.Setenv("XDG_CONFIG_HOME", child.Path("failure-settings"))
	child.JSON("failure-settings/devcorator/config.jsonc", map[string]string{"authSecret": secret})
	child.Setenv("NATIVE_ARGV", child.Path("failure-wrapped-native.argv"))
	child.Setenv("NATIVE_UP_STDOUT", child.Path("failure-delegated.json"))
	wrapped := run("managed", c.binary, append(append([]string{}, args...), "--overlay", profile))

	child.Equal(wrapped.Description, direct.Description)
	child.Equal(wrapped.ContainerID, direct.ContainerID)
	child.Equal(wrapped.ContainerID, "")
	// Staging wraps initializeCommand to preserve its original cwd; retain the actual delegated JSON.
	child.Equal(child.Read("failure-managed.json"), child.Read("failure-delegated.json"))
	child.Equal(child.Run("failure-unexpected-targets", "podman", "ps", "-aq", "--filter", "label="+ownerLabel+"="+child.Owner), "")
}

func (c *nativeOptions) exec(t *testing.T) {
	child := *c
	child.Lab = c.With(t)
	config := filepath.Join(c.project, ".devcontainer/devcontainer.json")
	ownerLabel := "devcorator.native-options=" + c.Owner

	child.RequireAbsent("container", c.Owner+"-options")

	// Cleanup is registered before startup so an interrupted native up still has an owner backstop.
	t.Cleanup(func() {
		ids := strings.Fields(child.Cleanup("podman", "ps", "-aq", "--no-trunc", "--filter", "label=devcorator.native-options="+c.Owner))

		for _, id := range ids {
			child.Cleanup("podman", "rm", "-f", id)
			child.Equal(child.Cleanup("podman", "ps", "-aq", "--no-trunc", "--filter", "id="+id), "")
			t.Logf("removed disposable native exec target %s", id)
		}
	})

	// Explicit ID labels disable the native CLI's workspace label inference.
	up := append(c.base("up"), "--config", config, "--id-label", ownerLabel,
		"--id-label", "devcontainer.local_folder="+c.project, "--id-label", "devcontainer.config_file="+config,
		"--mount-workspace-git-root=false", "--no-lockfile")
	type nativeUp struct {
		Outcome     string `json:"outcome"`
		ContainerID string `json:"containerId"`
	}

	started := labtest.Decode[nativeUp](t, []byte(child.Run("exec-target-up", c.native, up...)))

	child.Equal(started.Outcome, "success")
	child.Equal(len(started.ContainerID), 64)
	target := child.Target("exec-target", started.ContainerID, c.project)

	child.Equal(target.Config.Labels["devcontainer.local_folder"], c.project)
	child.Equal(target.Config.Labels["devcontainer.config_file"], config)

	t.Run("UpReusesNativeTarget", func(t *testing.T) {
		wrapped := child.With(t)

		wrapped.Setenv("NATIVE_ARGV", wrapped.Path("exec-target-wrapped.argv"))
		result := labtest.Decode[nativeUp](t, []byte(wrapped.Run("exec-target-wrapped-up", c.binary, up...)))

		wrapped.Equal(result, started)
		wrapped.Equal(wrapped.Target("exec-target-reused", result.ContainerID, c.project).Config.Labels, target.Config.Labels)
		wrapped.Equal(strings.Split(strings.TrimSuffix(string(wrapped.Read("exec-target-wrapped.argv")), "\x00"), "\x00"), up)
	})

	base := append(c.base("exec"), "--config", config, "--container-id", started.ContainerID)
	// The wrapper uses workspace/config to validate the target, then delegates by exact ID.
	delegated := []string{"exec", "--docker-path", "podman", "--docker-compose-path", "/usr/bin/false", "--container-id", started.ContainerID}

	cases := []struct {
		name    string
		options []string
	}{
		{"bare-boolean", []string{"--mount-workspace-git-root"}},
		{"inline-false", []string{"--mount-workspace-git-root=false"}},
		{"separate-false", []string{"--mount-workspace-git-root", "false"}},
		{"alias-false", []string{"--mountWorkspaceGitRoot", "false"}},
		{"hidden-boolean", []string{"--skip-feature-auto-mapping", "false"}},
		{"scalar-selector", []string{"--remote-env", "TOKEN=--profile=not-selected"}},
		{"inline-selector", []string{"--remote-env=TOKEN=--additional-features=not-json"}},
		{"array-nargs", []string{"--oci-auth-hardening", "--allow-cross-origin-auth-host", "example.test=auth.example.test"}},
		{"separator", []string{"--"}},
	}

	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			suffix := append([]string{}, test.options...)
			suffix = append(suffix, "sh", "-c", `printf '<%s>\n' "$@"; printf 'child stderr\n' >&2; exit 7`, "child",
				"1.0", "two words", "", `a'b"c`, "--profile", "--additional-features=bad", "--help", "--no-cache", "--", "tail")

			direct := append(append([]string{}, base...), suffix...)
			wrapped := append(append([]string{}, delegated...), suffix...)

			child.compareDelegated(t, "exec-"+test.name, direct, wrapped, 7, "child stderr")
			child.Equal(string(child.Read("exec-"+test.name+"-wrapped.json")), "<1.0>\n<two words>\n<>\n<a'b\"c>\n<--profile>\n<--additional-features=bad>\n<--help>\n<--no-cache>\n<-->\n<tail>\n")
		})
	}

	t.Run("RejectUnknownOption", func(t *testing.T) {
		// An explicit separator prevents an unknown option from consuming the child command.
		suffix := []string{"--not-a-native-option", "--", "true"}

		child.compareDelegated(t, "exec-unknown-option", append(base, suffix...), append(delegated, suffix...), 1, "Unknown argument")
	})

	t.Run("RejectUnknownInlineOption", func(t *testing.T) {
		suffix := []string{"--not-a-native-option=value", "true"}

		child.compareDelegated(t, "exec-unknown-inline-option", append(base, suffix...), append(delegated, suffix...), 1, "Unknown argument")
	})

	child.compareDelegated(t, "exec-success", append(base, "true"), append(delegated, "true"), 0, "")
	child.compare(t, "run-user-success", append(c.base("run-user-commands"), "--container-id", started.ContainerID, "--skip-non-blocking-commands=false"), 0, "")
	child.compare(t, "set-up-success", []string{"set-up", "--docker-path", "podman", "--container-id", started.ContainerID,
		"--config", config, "--skip-post-create", "false"}, 0, "")
}
