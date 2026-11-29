package nativecli_test

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/jonathan-tyler/devcorator/tests/internal/labtest"
)

func (parent *campaign) additional(t *testing.T) {
	c := parent.with(t)
	project := c.project("additional", map[string]any{c.ref("common"): map[string]any{"value": "project"}})
	features := map[string]any{c.ref("common"): map[string]any{"value": "overlay"}, c.ref("soft"): map[string]any{}}
	profile := c.profile("additional", features)
	features[c.ref("extra")] = map[string]any{}
	additional, err := json.Marshal(features)

	labtest.Must(t, err)
	c.protect("additional", project, profile)
	options := []string{"--overlay", relative(t, c.Repo, profile), "--additional-features", string(additional), "--additional-features", string(additional)}
	read := []string{"read-configuration", "--workspace-folder", relative(t, c.Repo, project), "--include-features-configuration"}
	read = append(read, options...)
	out, diagnostics, err := c.Command(labtest.Context(), "additional-read", c.binary, read...)

	labtest.Must(t, err)
	configuration := labtest.Decode[struct {
		Configuration struct {
			Features map[string]map[string]any `json:"features"`
		} `json:"configuration"`
	}](t, []byte(out))

	c.Equal(configuration.Configuration.Features[c.ref("common")]["value"], "project")
	c.Contains(diagnostics, "Warning: project options win")
	c.Equal(strings.Contains(diagnostics, "\x1b[33mWarning:"), false)
	build := []string{"build", "--workspace-folder", project, "--buildkit=never"}
	build = append(build, options...)
	buildResult := labtest.Decode[map[string]any](t, []byte(c.Run("additional-build", c.binary, build...)))
	c.Equal(buildResult["outcome"], "success")
	id := c.start("additional-up", c.binary, project, options...)
	installed := c.markers("additional", id)
	c.Equal(len(installed), 3)
	c.Equal(strings.Count(strings.Join(installed, "\n"), "common:project"), 1)
	c.Equal(strings.Contains(strings.Join(installed, "\n"), "common:overlay"), false)
	c.Contains(strings.Join(installed, "\n"), "soft:default")
	c.Contains(strings.Join(installed, "\n"), "extra:default")
	directProject := c.project("additional-direct", map[string]any{c.ref("common"): map[string]any{"value": "project"}})
	c.protect("additional-direct", directProject)
	features[c.ref("common")] = map[string]any{"value": "project"}
	directAdditional, err := json.Marshal(features)

	labtest.Must(t, err)
	directID := c.start("additional-direct", "devcontainer", directProject, "--additional-features", string(directAdditional))
	directInstalled := c.markers("additional-direct", directID)
	slices.Sort(installed)
	slices.Sort(directInstalled)
	c.Equal(installed, directInstalled)

	conflict, err := json.Marshal(map[string]any{c.ref("common"): map[string]any{"value": "conflicting"}})

	labtest.Must(t, err)
	c.Reject("additional-conflict", "conflicting", c.binary, "build", "--workspace-folder", project,
		"--overlay", profile, "--additional-features", string(conflict))
	c.Setenv("TERM", "xterm")
	c.terminalWarning(read)
	var structured map[string]any

	labtest.Must(t, json.Unmarshal(c.Read("tty-stdout.json"), &structured))
}
