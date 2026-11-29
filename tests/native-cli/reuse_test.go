package nativecli_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jonathan-tyler/devcorator/tests/internal/labtest"
)

// Ownership is an extra runtime label, not an explicit native lookup constraint.
func (c *campaign) reuseProject(name string) (string, string) {
	workspace := c.project(name, map[string]any{})
	config := filepath.Join(workspace, ".devcontainer/devcontainer.json")
	definition := labtest.Decode[map[string]any](c.T, c.Read(name+" project/.devcontainer/devcontainer.json"))

	definition["runArgs"] = []string{"--label=devcorator.test-consumer=" + c.Owner,
		"--cpus=1", "--memory=512m", "--pids-limit=128", "--security-opt=label=disable"}
	c.JSON(name+" project/.devcontainer/devcontainer.json", definition)
	return workspace, config
}

func (c *campaign) markerProfile(name, value string) (string, string) {
	features := map[string]any{c.ref("common"): map[string]any{"value": value}}
	additional, err := json.Marshal(features)

	labtest.Must(c.T, err)
	return c.profile(name, features), string(additional)
}

func (c *campaign) observedUp(name, program, workspace, config string, reused bool, options ...string) string {
	args := []string{"up", "--workspace-folder", workspace, "--docker-path", "podman",
		"--docker-compose-path", "/usr/bin/false", "--buildkit=never", "--mount-workspace-git-root=false"}

	if config != "" {
		args = append(args, "--config", config)
	}

	if program == "devcontainer" {
		args = append(args, "--no-lockfile")
	}

	args = append(args, options...)
	out, diagnostics, err := c.Command(labtest.Context(), name, program, args...)

	labtest.Must(c.T, err)
	result := labtest.Decode[struct{ Outcome, ContainerID string }](c.T, []byte(out))

	c.Equal(result.Outcome, "success")
	c.Equal(len(result.ContainerID), 64)
	c.Equal(strings.Contains(out, "Warning:"), false)
	c.Equal(strings.Contains(out, `"reused"`), false)
	c.inspectSubject(name, result.ContainerID)
	c.Equal(strings.TrimSpace(c.Run(name+"-state", "podman", "inspect", "--format", "{{.Id}} {{.State.Status}}", result.ContainerID)), result.ContainerID+" running")

	if program == c.binary {
		c.Equal(strings.Contains(diagnostics, "Warning: using existing container"), reused)
		c.Equal(strings.Contains(diagnostics, "could not establish"), false)

		if reused {
			c.Contains(diagnostics, result.ContainerID)
			c.Contains(diagnostics, "not installed anew")
			c.Contains(diagnostics, "installed customization may differ")
		}
	}

	return result.ContainerID
}

func (c *campaign) inspectSubject(name, id string) labtest.Container {
	containers := labtest.Decode[[]labtest.Container](c.T, []byte(c.Run(name+"-inspect", "podman", "inspect", id)))

	c.Equal(len(containers), 1)
	c.Equal(containers[0].ID, id)
	c.Equal(containers[0].Config.Labels["devcorator.test-consumer"], c.Owner)

	for _, mount := range containers[0].Mounts {
		c.Equal(strings.HasSuffix(mount.Destination, ".sock"), false)
	}

	return containers[0]
}

func (parent *campaign) reuse(t *testing.T) {
	t.Run("Histories", parent.reuseHistories)
	t.Run("Association", parent.reuseAssociation)
	t.Run("ExplicitAndLegacyLabels", parent.reuseLabels)
	t.Run("DuplicateAndReplacement", parent.reuseReplacement)
	t.Run("OverrideRoots", parent.reuseOverrideRoots)
}

func (parent *campaign) reuseOverrideRoots(t *testing.T) {
	for _, source := range []string{"explicit", "native-default"} {
		t.Run(source, func(t *testing.T) {
			c := parent.with(t)
			name := "override-" + source
			workspace, config := c.reuseProject(name)
			definition := labtest.Decode[map[string]any](t, c.Read(name+" project/.devcontainer/devcontainer.json"))
			collection := name + " project/.devcontainer/local"

			c.feature(collection, "common", "1.0.0", nil)
			c.Write(name+" project/.devcontainer/payload", []byte("source-root-build-bytes\n"), 0644)
			c.Write(name+" project/.devcontainer/Containerfile", []byte(fmt.Sprintf(
				"FROM %s\nUSER 0\nCOPY payload /usr/local/share/override-payload\nUSER nonroot\n", c.image)), 0644)
			delete(definition, "image")
			definition["build"] = map[string]any{"dockerfile": "Containerfile", "context": "."}
			definition["features"] = map[string]any{"./local/common": map[string]any{"value": "source-root"}}
			c.JSON(name+" contents/override.json", definition)
			override := c.Path(name + " contents/override.json")
			profile := c.profile(name, map[string]any{c.ref("extra"): map[string]any{}})
			sourceArg := config

			if source == "native-default" {
				labtest.Must(t, os.Remove(config))
				sourceArg = ""
			}

			c.protect(name+"-sources", workspace, c.Path(name+" contents"), profile)
			args := []string{"--workspace-folder", workspace, "--override-config", override,
				"--docker-path", "podman", "--docker-compose-path", "/usr/bin/false", "--overlay", profile}

			if sourceArg != "" {
				args = append(args, "--config", sourceArg)
			}

			c.Run(name+"-read", c.binary, append([]string{"read-configuration"}, args...)...)
			c.Run(name+"-build", c.binary, append([]string{"build", "--buildkit=never"}, args...)...)
			id := c.observedUp(name+"-fresh", c.binary, workspace, sourceArg, false,
				"--overlay", profile, "--override-config", override)
			before := c.inspectSubject(name+"-before", id)

			c.Equal(before.Config.Labels["devcontainer.config_file"], config)
			c.Equal(c.Run(name+"-payload", "podman", "exec", id, "cat", "/usr/local/share/override-payload"), "source-root-build-bytes\n")
			installed := c.Run(name+"-markers", "podman", "exec", id, "cat", "/usr/local/share/native-feature-markers")

			c.Contains(installed, "common:source-root\n")
			c.Contains(installed, "extra:default\n")
			c.Equal(c.observedUp(name+"-native-reuse", "devcontainer", workspace, sourceArg, true, "--override-config", override), id)
			c.JSON(name+" other contents/override.json", definition)
			otherOverride := c.Path(name + " other contents/override.json")

			c.protect(name+"-other-override", c.Path(name+" other contents"))
			c.Equal(c.observedUp(name+"-wrapped-reuse", c.binary, workspace, sourceArg, true,
				"--overlay", profile, "--override-config", otherOverride), id)
			c.Equal(c.Run(name+"-retained-markers", "podman", "exec", id, "cat", "/usr/local/share/native-feature-markers"), installed)
			c.Equal(c.inspectSubject(name+"-after", id).Image, before.Image)
		})
	}
}

func (parent *campaign) reuseHistories(t *testing.T) {
	c := parent.with(t)
	profileA, additionalA := c.markerProfile("reuse-a", "existing")
	profileB, _ := c.markerProfile("reuse-b", "requested")

	c.protect("reuse-profiles", profileA, profileB)

	for _, origin := range []string{"native-plain", "native-profile", "wrapped-profile"} {
		t.Run(origin, func(t *testing.T) {
			c := c.with(t)
			workspace, config := c.reuseProject("reuse-" + origin)
			program := "devcontainer"
			var options []string

			if origin == "native-profile" {
				options = []string{"--additional-features", additionalA}
			} else if origin == "wrapped-profile" {
				program, options = c.binary, []string{"--overlay", profileA}
			}

			c.protect("reuse-"+origin, workspace)
			id := c.observedUp(origin+"-fresh", program, workspace, config, false, options...)
			before := c.inspectSubject(origin+"-before", id)
			want := "common:existing\n"

			if origin == "native-plain" {
				c.Run(origin+"-plain-marker", "podman", "exec", "--user", "0", id, "sh", "-c",
					"printf 'native-no-feature\\n' > /usr/local/share/native-feature-markers")
				want = "native-no-feature\n"
			}

			c.Equal(c.Run(origin+"-initial-bytes", "podman", "exec", id, "cat", "/usr/local/share/native-feature-markers"), want)
			c.Equal(c.observedUp(origin+"-ordinary-wrapped", c.binary, workspace, config, true), id)

			for _, state := range []string{"running", "stopped"} {
				for _, profile := range []string{profileA, profileB} {
					name := origin + "-" + state + "-" + filepath.Base(filepath.Dir(profile)) + "-" + filepath.Base(profile)

					if state == "stopped" {
						c.Run(name+"-stop", "podman", "stop", id)
						c.Equal(strings.TrimSpace(c.Run(name+"-stopped", "podman", "inspect", "--format", "{{.State.Status}}", id)), "exited")
					}

					c.Equal(c.observedUp(name, c.binary, workspace, config, true, "--overlay", profile), id)
					c.Equal(c.Run(name+"-bytes", "podman", "exec", id, "cat", "/usr/local/share/native-feature-markers"), want)
					c.Equal(c.inspectSubject(name+"-after", id).Image, before.Image)
				}
			}

			c.Equal(c.observedUp(origin+"-back-to-native", "devcontainer", workspace, config, true), id)
			c.Equal(before.Config.Labels["devcontainer.local_folder"], workspace)
			c.Equal(before.Config.Labels["devcontainer.config_file"], config)
			c.Equal(before.Config.Labels["devcorator.overlay_profile_folder"], "")
		})
	}
}

func (parent *campaign) reuseAssociation(t *testing.T) {
	c := parent.with(t)
	workspace, config := c.reuseProject("association")
	otherWorkspace, _ := c.reuseProject("association-other")
	profile, _ := c.markerProfile("association", "first")
	id := c.observedUp("association-first", c.binary, workspace, config, false, "--overlay", profile)
	definition := labtest.Decode[map[string]any](t, c.Read("association project/.devcontainer/devcontainer.json"))

	definition["name"] = "Changed display name"
	c.JSON("association project/.devcontainer/alternate.json", definition)
	otherConfig := filepath.Join(workspace, ".devcontainer/alternate.json")
	otherID := c.observedUp("association-other-config", c.binary, workspace, otherConfig, false, "--overlay", profile)

	c.Equal(otherID == id, false)
	thirdID := c.observedUp("association-other-workspace", c.binary, otherWorkspace, config, false, "--overlay", profile)

	c.Equal(thirdID == id || thirdID == otherID, false)
	c.Equal(c.inspectSubject("association-third", thirdID).Config.Labels["devcontainer.local_folder"], otherWorkspace)
	c.Equal(c.inspectSubject("association-third-source", thirdID).Config.Labels["devcontainer.config_file"], config)
	definition["workspaceFolder"] = "/incidental-display-path"
	definition["image"] = "unused.invalid/not-a-new-identity:latest"
	c.JSON("association project/.devcontainer/devcontainer.json", definition)
	c.markerProfile("association", "changed-at-same-path")
	c.protect("association-changed", workspace, otherWorkspace, profile)
	c.Equal(c.observedUp("association-changed-contents", c.binary, workspace, config, true, "--overlay", profile), id)
	c.Equal(c.Run("association-retained-bytes", "podman", "exec", id, "cat", "/usr/local/share/native-feature-markers"), "common:first\n")
	c.Equal(c.observedUp("association-direct-after-change", "devcontainer", workspace, config, true), id)
}

func (parent *campaign) reuseLabels(t *testing.T) {
	c := parent.with(t)
	profile, additional := c.markerProfile("labels", "native")
	workspace, config := c.reuseProject("explicit-labels")
	otherWorkspace, otherConfig := c.reuseProject("explicit-other")
	labels := []string{"--id-label", "synthetic.subject=" + c.Owner + "-explicit", "--id-label", "synthetic.kind=explicit"}

	c.protect("explicit-label-sources", workspace, otherWorkspace, profile)
	options := append(append([]string{}, labels...), "--additional-features", additional)
	id := c.observedUp("explicit-native", "devcontainer", workspace, config, false, options...)
	before := c.inspectSubject("explicit-before", id)

	c.Equal(before.Config.Labels["devcontainer.local_folder"], "")
	c.Equal(before.Config.Labels["devcontainer.config_file"], "")
	c.Equal(before.Config.Labels["synthetic.subject"], c.Owner+"-explicit")
	options = append(append([]string{}, labels...), "--overlay", profile)
	c.Equal(c.observedUp("explicit-wrapped-other-source", c.binary, otherWorkspace, otherConfig, true, options...), id)
	c.Equal(c.Run("explicit-retained-bytes", "podman", "exec", id, "cat", "/usr/local/share/native-feature-markers"), "common:native\n")
	legacyWorkspace, legacyConfig := c.reuseProject("legacy-labels")

	c.protect("legacy-label-sources", legacyWorkspace)
	legacy := c.observedUp("legacy-native", "devcontainer", legacyWorkspace, legacyConfig, false,
		"--id-label", "devcontainer.local_folder="+legacyWorkspace, "--additional-features", additional)

	c.Equal(c.inspectSubject("legacy-before", legacy).Config.Labels["devcontainer.config_file"], "")
	c.Run("legacy-stop", "podman", "stop", legacy)
	c.Equal(c.observedUp("legacy-wrapped", c.binary, legacyWorkspace, legacyConfig, true, "--overlay", profile), legacy)
	c.Equal(c.inspectSubject("legacy-after", legacy).Config.Labels["devcontainer.config_file"], "")
}

func (parent *campaign) reuseReplacement(t *testing.T) {
	c := parent.with(t)
	workspace, config := c.reuseProject("duplicates")
	profileA, _ := c.markerProfile("duplicates-a", "old")
	profileB, _ := c.markerProfile("duplicates-b", "new")
	definition := labtest.Decode[map[string]any](t, c.Read("duplicates project/.devcontainer/devcontainer.json"))

	c.JSON("duplicates project/.devcontainer/other.json", definition)
	c.protect("duplicates-sources", workspace, profileA, profileB)
	sameWorkspace := c.observedUp("duplicates-other-config", c.binary, workspace,
		filepath.Join(workspace, ".devcontainer/other.json"), false, "--overlay", profileA)

	first := c.observedUp("duplicates-first", c.binary, workspace, config, false, "--overlay", profileA)
	image := c.inspectSubject("duplicates-first-image", first).Image
	second := strings.TrimSpace(c.Run("duplicates-second-create", "podman", "run", "-d",
		"--label", "devcontainer.local_folder="+workspace, "--label", "devcontainer.config_file="+config,
		"--label", "devcorator.test-consumer="+c.Owner, "--user", "nonroot", "--memory=128m", "--pids-limit=64",
		"--mount", "type=bind,source="+workspace+",target="+workspace, image, "sleep", "infinity"))

	c.Equal(second == first, false)
	c.inspectSubject("duplicates-second", second)
	native := c.observedUp("duplicates-native-selection", "devcontainer", workspace, config, true)
	wrapped := c.observedUp("duplicates-wrapped-selection", c.binary, workspace, config, true, "--overlay", profileB)

	c.Equal(wrapped, native)
	c.Equal(wrapped == first || wrapped == second, true)
	c.Equal(c.Run("duplicates-retained-bytes", "podman", "exec", wrapped, "cat", "/usr/local/share/native-feature-markers"), "common:old\n")
	replaceWorkspace, replaceConfig := c.reuseProject("replacement")
	replaceDefinition := labtest.Decode[map[string]any](t, c.Read("replacement project/.devcontainer/devcontainer.json"))

	c.JSON("replacement project/.devcontainer/other.json", replaceDefinition)
	c.protect("replacement-sources", replaceWorkspace)
	retained := c.observedUp("replacement-different-config", c.binary, replaceWorkspace,
		filepath.Join(replaceWorkspace, ".devcontainer/other.json"), false, "--overlay", profileA)
	old := c.observedUp("replacement-original", c.binary, replaceWorkspace, replaceConfig, false, "--overlay", profileA)

	replacement := c.observedUp("replacement-explicit", c.binary, replaceWorkspace, replaceConfig, false,
		"--overlay", profileB, "--remove-existing-container")

	c.Equal(replacement == old, false)
	c.Equal(c.Run("replacement-installed-bytes", "podman", "exec", replacement, "cat", "/usr/local/share/native-feature-markers"), "common:new\n")
	c.Equal(strings.TrimSpace(c.Run("replacement-removed-id", "podman", "ps", "-aq", "--no-trunc", "--filter", "id="+old)), "")
	c.inspectSubject("replacement-different-config-preserved", retained)
	c.Equal(c.Run("replacement-different-config-bytes", "podman", "exec", retained, "cat", "/usr/local/share/native-feature-markers"), "common:old\n")

	for index, other := range []string{first, second} {
		name := "replacement-duplicate-" + string(rune('a'+index))

		c.inspectSubject(name+"-preserved", other)
		c.Equal(c.Run(name+"-bytes", "podman", "exec", other, "cat", "/usr/local/share/native-feature-markers"), "common:old\n")
	}

	c.inspectSubject("replacement-same-workspace-preserved", sameWorkspace)
	c.Equal(c.Run("replacement-same-workspace-bytes", "podman", "exec", sameWorkspace, "cat", "/usr/local/share/native-feature-markers"), "common:old\n")
}
