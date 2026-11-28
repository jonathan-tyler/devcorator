package main_test

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestOrdinaryNativeLookupDoesNotDiscoverOrPrompt(t *testing.T) {
	binary := forwardingBinary(t)

	for _, operation := range []string{"up", "build", "read-configuration"} {
		for _, profile := range []bool{false, true} {
			for _, layout := range []string{"conventional", "flat", "missing", "malformed"} {
				t.Run(fmt.Sprintf("%s/profile=%v/%s", operation, profile, layout), func(t *testing.T) {
					command, observation := controlledCommand(t, binary, operation)
					installControlledEngine(t, command)
					command.Env = append(command.Env, "ENDPOINT_LOOKUP=1")
					projectFile(t, command.Dir, "nested/.devcontainer.json", `{"image":"nested-decoy"}`)
					projectFile(t, command.Dir, ".devcontainer/named/devcontainer.json", `{"image":"named-decoy"}`)
					home := strings.TrimPrefix(command.Env[1], "HOME=")
					projectFile(t, home, "devcorator/overlay-profiles", "not a directory; scanning must fail")

					if profile {
						command.Args = append(command.Args, "--overlay", "./profile")
						projectFile(t, command.Dir, "profile/devcontainer.json", `{"features":{}}`)
					}

					switch layout {
					case "conventional":
						projectFile(t, command.Dir, ".devcontainer/devcontainer.json", `{"image":"conventional-image"}`)
						projectFile(t, command.Dir, ".devcontainer.json", `{"image":"flat-decoy"}`)
					case "flat":
						projectFile(t, command.Dir, ".devcontainer.json", `{"image":"flat-image"}`)
					case "malformed":
						projectFile(t, command.Dir, ".devcontainer/devcontainer.json", `{malformed`)
						projectFile(t, command.Dir, ".devcontainer.json", `{"image":"flat-decoy"}`)
					}

					var stdout bytes.Buffer
					command.Stdout = &stdout
					transcript, err := terminalChoices(t, command, nil)

					if strings.Contains(transcript, "Select project configuration") || strings.Contains(transcript, "Select overlay profile") || strings.Contains(transcript, "ignored project candidate") || strings.Contains(transcript, "overlay profile collection") {
						t.Fatalf("ordinary lookup discovered or prompted: %q", transcript)
					}

					if layout == "missing" || layout == "malformed" {
						exit, ok := err.(*exec.ExitError)

						if !ok || exit.ExitCode() != 41 || !strings.Contains(transcript, "controlled native configuration lookup failed") || stdout.Len() != 0 {
							t.Fatalf("native lookup failure changed: %v stdout=%q stderr=%q", err, stdout.String(), transcript)
						}
					} else {
						if err != nil || observe(t, observation).Config["image"] != layout+"-image" {
							t.Fatalf("native default changed: %v %q", err, transcript)
						}

						if !profile {
							for _, argument := range observe(t, observation).Args {
								if argument == "--config" || argument == "--override-config" {
									t.Fatal("ordinary native lookup rewritten to a discovered config")
								}
							}
						}
					}
				})
			}
		}
	}
}

func TestExternalDefinitionKeepsExplicitCallerWorkspace(t *testing.T) {
	binary := forwardingBinary(t)

	for _, operation := range []string{"up", "build", "read-configuration"} {
		command, observation := controlledCommand(t, binary, operation, "--workspace-folder", ".", "--config", "./definitions/.devcontainer/devcontainer.json", "--overlay", "./profiles/agent")
		installControlledEngine(t, command)
		sources := map[string]string{
			"definitions/.devcontainer/devcontainer.json":                 `{"image":"external-image","remoteUser":"developer","features":{"./feature":{}}}`,
			"definitions/.devcontainer/feature/devcontainer-feature.json": `{"id":"definition-feature"}`,
			"profiles/agent/devcontainer.json":                            `{"features":{"./feature":{}}}`,
			"profiles/agent/feature/devcontainer-feature.json":            `{"id":"profile-feature"}`,
			"feature/devcontainer-feature.json":                           `{"id":"caller-decoy"}`,
		}

		for relative, contents := range sources {
			projectFile(t, command.Dir, relative, contents)
		}

		if output, err := command.CombinedOutput(); err != nil {
			t.Fatalf("external definition: %v %s", err, output)
		}

		observed := observe(t, observation)
		identities := map[any]bool{}

		for _, metadata := range observed.Metadata {
			identities[metadata["id"]] = true
		}

		if observed.Config["workspaceMount"] != "source="+command.Dir+",target=/workspaces/"+filepath.Base(command.Dir)+",type=bind" || observed.Config["image"] != "external-image" || !identities["definition-feature"] || !identities["profile-feature"] || identities["caller-decoy"] {
			t.Fatalf("caller/config/profile bases confused: %+v", observed)
		}

		if operation == "up" && !strings.Contains(strings.Join(observed.Args, "|"), "devcontainer.local_folder="+command.Dir) {
			t.Fatalf("original runtime workspace identity lost: %v", observed.Args)
		}

		for relative, expected := range sources {
			if data, err := os.ReadFile(filepath.Join(command.Dir, relative)); err != nil || string(data) != expected {
				t.Fatalf("source changed: %s", relative)
			}
		}
	}
}

func TestPickUnsupportedAndOpaqueChildArguments(t *testing.T) {
	binary := forwardingBinary(t)

	for _, operation := range []string{"features", "outdated", "future-native-command"} {
		command := exec.Command(binary, operation, "--pick")
		command.Env = []string{"PATH=/nonexistent", "HOME=" + t.TempDir()}
		output, err := command.CombinedOutput()

		if err == nil || !strings.Contains(string(output), "--pick is supported only") {
			t.Fatalf("unsupported --pick: %v %s", err, output)
		}
	}

	for _, boundary := range [][]string{{"exec", "--", "child", "--pick", "argument with spaces"}, {"exec", "child", "--pick", "argument with spaces"}} {
		command, observation := controlledCommand(t, binary, boundary...)
		installLifecycleRuntime(t, command, []runtimeSubject{subject("selected", command.Dir, command.Dir+"/config.json", "running")})

		if output, err := command.CombinedOutput(); err != nil {
			t.Fatalf("opaque child: %v %s", err, output)
		}

		if !strings.Contains(strings.Join(observe(t, observation).Args, "|"), "child|--pick|argument with spaces") {
			t.Fatal("child argv was intercepted")
		}
	}
}
