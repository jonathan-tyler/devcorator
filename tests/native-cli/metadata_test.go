package nativecli_test

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jonathan-tyler/devcorator/components/overlayprofiles"
	"github.com/jonathan-tyler/devcorator/tests/internal/labtest"
)

// TestNativeMetadata needs no Feature registry. Its subjects use only local resources.
func TestNativeMetadata(t *testing.T) {
	l := labtest.Open(t, filepath.Join(os.Getenv("FEATURE_OUTPUT"), "local-metadata"), os.Getenv("FEATURE_OWNER"))
	labtest.Must(t, os.Mkdir(l.Dir, 0700))
	l.ProtectRepository()

	for _, name := range []string{"tmp", "settings", "docker"} {
		labtest.Must(t, os.Mkdir(l.Path(name), 0700))
	}

	t.Setenv("TMPDIR", l.Path("tmp"))
	l.Setenv("TMPDIR", l.Path("tmp"))
	l.Setenv("XDG_CONFIG_HOME", l.Path("settings"))
	l.Setenv("DOCKER_CONFIG", l.Path("docker"))
	l.Setenv("REGISTRY_AUTH_FILE", l.Path("registry-auth.json"))
	l.Write("registry-auth.json", []byte("{}\n"), 0600)
	c := &campaign{Lab: l, binary: l.Binary(""), image: "localhost/" + l.Owner + "-metadata:latest"}
	l.Equal(strings.TrimSpace(l.Run("cli-version", "devcontainer", "--version")), overlayprofiles.SupportedDevContainerCLI())
	l.Equal(strings.TrimSpace(l.Run("rootless", "podman", "info", "--format", "{{.Host.Security.Rootless}}")), "true")
	l.Run("engine-version", "podman", "version")
	images := strings.Fields(l.Run("images-before", "podman", "images", "-aq", "--no-trunc"))
	l.Run("base-build", "podman", "build", "--jobs=1", "--memory=512m", "--tag", c.image, "tests/profile-runtime/fixture")

	t.Cleanup(func() {
		ids := strings.Fields(l.Cleanup("podman", "ps", "-aq", "--no-trunc", "--filter", "label=devcorator.test-consumer="+l.Owner))

		for _, id := range ids {
			l.Cleanup("podman", "rm", "-f", id)
			l.Equal(l.Cleanup("podman", "ps", "-aq", "--no-trunc", "--filter", "id="+id), "")
			t.Logf("removed owned disposable target %s", id)
		}

		l.Cleanup("podman", "image", "untag", c.image)
	})

	sentinel := strings.TrimSpace(l.Run("sentinel-create", "podman", "run", "-d", "--label", "devcorator.test-consumer="+l.Owner,
		"--memory=128m", "--pids-limit=64", c.image, "sleep", "infinity"))
	l.Run("sentinel-write", "podman", "exec", sentinel, "sh", "-c", "printf 'unrelated data\\n' > /tmp/sentinel")
	c.protect("settings", l.Path("settings"), l.Path("docker"), l.Path("registry-auth.json"))
	t.Cleanup(func() {
		l.Equal(l.Run("sentinel-data-after", "podman", "exec", sentinel, "cat", "/tmp/sentinel"), "unrelated data\n")
		l.Equal(strings.TrimSpace(l.Run("sentinel-state-after", "podman", "inspect", "--format", "{{.Id}} {{.State.Status}}", sentinel)), sentinel+" running")
		after := strings.Fields(l.Run("images-after", "podman", "images", "-aq", "--no-trunc"))

		for _, image := range images {
			l.Equal(slices.Contains(after, image), true)
		}
	})

	t.Run("Untouched", c.untouchedMetadata)
	t.Run("InstalledOrder", c.localInstalledOrder)
}

func (c *campaign) localMarker(folder, id, marker, ordering string) string {
	metadata := "{\n  \"id\":\"" + id + "\", \"version\":\"1.0.0\", \"name\":\"Local metadata proof\",\n" +
		"  \"future\": {\"reference\":\"./z-support\", \"enabled\":true}" + ordering + "\n}\n"

	c.Write(folder+"/devcontainer-feature.json", []byte(metadata), 0600)
	c.Write(folder+"/resource.txt", []byte(marker+"\n"), 0600)
	c.Copy(filepath.Join(c.Repo, "tests/native-cli/fixture/local-metadata/install.sh"), c.Path(folder+"/install.sh"))
	return metadata
}

func (parent *campaign) untouchedMetadata(t *testing.T) {
	for _, root := range []string{"project", "profile"} {
		for _, scenario := range []struct{ name, ordering string }{
			{"absent", ""},
			{"valid", ",\n  \"installsAfter\": [ \"./unselected\" ]"},
			{"null", ",\n  \"installsAfter\": null"},
			{"malformed", ",\n  \"installsAfter\": \"./unselected\""},
		} {
			t.Run(root+"/"+scenario.name, func(t *testing.T) {
				c := parent.with(t)
				var results []metadataOutcome

				for _, mode := range []string{"direct", "wrapped"} {
					name := root + "-" + scenario.name + "-" + mode
					features := map[string]any{"./proof": map[string]any{}}
					projectFeatures := features
					profileFeatures := map[string]any{}
					profileFolder := name + " profile"
					folder := name + " project/.devcontainer"

					if root == "profile" {
						// Native local Features must stay beneath the workspace's .devcontainer root.
						// Both selectors point at the same profile-owned bytes, without metadata edits.
						profileFolder = name + " project/.devcontainer/profile"
						folder = profileFolder
						profileFeatures = features
						projectFeatures = map[string]any{}

						if mode == "direct" {
							projectFeatures = map[string]any{"./profile/proof": map[string]any{}}
						}
					}

					project := c.project(name, projectFeatures)
					profile := c.Path(profileFolder)
					config := filepath.Join(project, ".devcontainer/devcontainer.json")
					c.JSON(profileFolder+"/devcontainer.json", map[string]any{"features": profileFeatures})
					metadata := c.localMarker(folder+"/proof", "proof", root+"-proof", scenario.ordering)
					c.protect(name, project, profile)
					program := "devcontainer"
					options := []string{"--config", config, "--no-lockfile"}

					if mode == "wrapped" {
						program = c.binary
						options = []string{"--overlay", profile, "--config", config}
						c.preparedMetadata(name, project, profile, map[string]string{root + "-proof\n": metadata}, nil)
					}

					result := c.metadataUp(name, program, project, options...)
					results = append(results, result)

					if result.Code == 0 {
						c.Equal(result.Markers, root+"-proof\n")
					}
				}

				c.Equal(results[1].Code, results[0].Code)
				c.Equal(results[1].Outcome, results[0].Outcome)
				c.Equal(results[1].Description, results[0].Description)
				c.Equal(results[1].Markers, results[0].Markers)

				if scenario.name == "absent" || scenario.name == "valid" {
					c.Equal(results[0].Code, 0)
				} else if scenario.name == "malformed" {
					c.Equal(results[0].Code != 0, true)
					c.Contains(results[0].Description, "Legacy feature '.' not supported")
				}

				c.JSON(root+"-"+scenario.name+"-comparison.json", results)
			})
		}
	}
}

type metadataOutcome struct {
	Code        int
	Outcome     string
	Description string
	Markers     string
}

func (c *campaign) metadataUp(name, program, project string, options ...string) metadataOutcome {
	args := []string{"up", "--workspace-folder", project, "--docker-path", "podman", "--docker-compose-path", "/usr/bin/false",
		"--id-label", "devcontainer.local_folder=" + project, "--id-label", "devcorator.test-consumer=" + c.Owner,
		"--buildkit=never", "--mount-workspace-git-root=false"}

	out, diagnostics, err := c.Command(labtest.Context(), name, program, append(args, options...)...)
	code := 0

	if err != nil {
		var failure *exec.ExitError

		if !errors.As(err, &failure) {
			c.T.Fatalf("native command did not exit normally: %v", err)
		}

		code = failure.ExitCode()
	}

	result := labtest.Decode[struct{ Outcome, Description, ContainerID string }](c.T, []byte(out))
	observed := metadataOutcome{Code: code, Outcome: result.Outcome, Description: result.Description}
	c.Equal(diagnostics != "", true)

	if code == 0 {
		c.Equal(result.Outcome, "success")
		c.Equal(len(result.ContainerID), 64)
		c.Target(name+"-independent", result.ContainerID, project)
		observed.Markers = c.Run(name+"-installed", "podman", "exec", result.ContainerID, "cat", "/usr/local/share/local-feature-markers")
	} else {
		c.Equal(result.Outcome, "error")
		c.Equal(result.ContainerID, "")
		c.Equal(result.Description != "", true)
		c.Contains(diagnostics, result.Description)
		c.Equal(strings.TrimSpace(c.Run(name+"-no-target", "podman", "ps", "-aq", "--filter", "label=devcontainer.local_folder="+project)), "")
	}

	return observed
}

func (parent *campaign) localInstalledOrder(t *testing.T) {
	c := parent.with(t)
	features := map[string]any{"./a-ordered": map[string]any{}, "./z-support": map[string]any{}}
	project := c.project("ordered", features)
	profile := c.profile("ordered", features)
	mountSource := c.Path("ordered mount")

	c.Write("ordered mount/payload", []byte("profile runtime bytes\n"), 0600)
	c.JSON("ordered profile/devcontainer.json", map[string]any{
		"features": features,
		"mounts":   []string{"source=" + mountSource + ",target=/metadata-runtime-proof,type=bind,readonly"},
	})

	originals := map[string]string{}
	edges := map[string]string{"project-ordered\n": "project-support\n", "profile-ordered\n": "profile-support\n"}

	for _, source := range []struct{ name, folder string }{
		{"project", "ordered project/.devcontainer"}, {"profile", "ordered profile"},
	} {
		originals[source.name+"-support\n"] = c.localMarker(source.folder+"/z-support", "z-support", source.name+"-support", "")
		originals[source.name+"-ordered\n"] = c.localMarker(source.folder+"/a-ordered", "a-ordered", source.name+"-ordered",
			`, "installsAfter": [ "./z-supp\u006frt", "./unselected" ]`)
	}

	c.protect("ordered", project, profile, mountSource)
	c.preparedMetadata("ordered", project, profile, originals, edges)
	id := c.start("ordered", c.binary, project, "--overlay", profile)
	installed := strings.Fields(c.Run("ordered-installed", "podman", "exec", id, "cat", "/usr/local/share/local-feature-markers"))
	sorted := slices.Clone(installed)
	slices.Sort(sorted)
	c.Equal(sorted, []string{"profile-ordered", "profile-support", "project-ordered", "project-support"})

	for _, source := range []string{"project", "profile"} {
		if slices.Index(installed, source+"-support") >= slices.Index(installed, source+"-ordered") {
			t.Fatalf("lost %s local ordering edge: %v", source, installed)
		}
	}

	config := strings.TrimSpace(c.Run("ordered-effective-config", "podman", "inspect", "--format", `{{index .Config.Labels "devcorator.effective-config"}}`, id))
	c.assertStagedMetadata("ordered-installed", config, originals, edges)
	c.Equal(c.Run("ordered-mounted-bytes", "podman", "exec", id, "cat", "/metadata-runtime-proof/payload"), "profile runtime bytes\n")
	c.Equal(strings.TrimSpace(c.Run("ordered-mount-identity", "podman", "inspect", "--format",
		`{{range .Mounts}}{{if eq .Destination "/metadata-runtime-proof"}}{{.Type}} {{.Source}} {{.RW}}{{end}}{{end}}`, id)), "bind "+mountSource+" false")
	_, diagnostic, err := c.Command(labtest.Context(), "ordered-readonly-denial", "podman", "exec", id,
		"sh", "-c", "printf changed > /metadata-runtime-proof/payload")

	c.Equal(err != nil, true)
	c.Contains(diagnostic, "Read-only file system")
}

func (c *campaign) preparedMetadata(name, project, profile string, originals, edges map[string]string) {
	effective, _, release, err := overlayprofiles.PrepareCommand(labtest.Context(), overlayprofiles.OverlayProfilesApplyRequest{
		WorkspaceFolder: project, OverlayProfileFolder: profile,
	}, io.Discard)

	labtest.Must(c.T, err)
	defer release()
	c.assertStagedMetadata(name, effective.Config, originals, edges)
}

func (c *campaign) assertStagedMetadata(name, config string, originals, edges map[string]string) {
	data, err := os.ReadFile(config)

	labtest.Must(c.T, err)
	definition := labtest.Decode[struct{ Features map[string]json.RawMessage }](c.T, data)
	references := map[string]string{}
	staged := map[string]string{}

	for reference := range definition.Features {
		folder := filepath.Join(filepath.Dir(config), reference)
		resource, err := os.ReadFile(filepath.Join(folder, "resource.txt"))

		labtest.Must(c.T, err)
		metadata, err := os.ReadFile(filepath.Join(folder, "devcontainer-feature.json"))

		labtest.Must(c.T, err)
		references[string(resource)] = reference
		staged[string(resource)] = string(metadata)
	}

	c.Equal(len(staged), len(originals))

	for marker, original := range originals {
		want := original

		if target, rewritten := edges[marker]; rewritten {
			c.Equal(references[target] != "", true)
			replacement, err := json.Marshal(references[target])

			labtest.Must(c.T, err)
			want = strings.Replace(original, `"./z-supp\u006frt"`, string(replacement), 1)
		}

		c.Equal(staged[marker], want)
	}

	c.JSON(name+"-staged-metadata.json", staged)
	c.JSON(name+"-staged-references.json", references)
}
