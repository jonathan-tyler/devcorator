package nativecli_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jonathan-tyler/devcorator/tests/internal/labtest"
)

func (c *campaign) ref(id string) string { return c.root + "/" + id + ":1" }

func (c *campaign) feature(collection, id, version string, extra map[string]any) {
	definition := map[string]any{
		"id": id, "name": "Synthetic " + id, "version": version,
		"options": map[string]any{
			"marker": map[string]any{"type": "string", "default": id},
			"value":  map[string]any{"type": "string", "default": "default"},
		},
	}

	for key, value := range extra {
		definition[key] = value
	}

	c.JSON(collection+"/"+id+"/devcontainer-feature.json", definition)
	c.Copy(filepath.Join(c.Repo, "tests/native-cli/fixture/install.sh"), c.Path(collection+"/"+id+"/install.sh"))
	labtest.Must(c.T, os.Chmod(c.Path(collection+"/"+id+"/install.sh"), 0755))
}

func (c *campaign) publishMarkers() {
	shared := map[string]any{c.ref("common"): map[string]any{"value": "shared"}}
	c.feature("markers", "common", "1.0.0", nil)
	c.feature("markers", "extra", "1.0.0", nil)
	c.feature("markers", "left", "1.0.0", map[string]any{"dependsOn": shared})
	c.feature("markers", "right", "1.0.0", map[string]any{"dependsOn": shared})
	c.feature("markers", "different", "1.0.0", map[string]any{"dependsOn": map[string]any{c.ref("common"): map[string]any{"value": "distinct"}}})
	c.feature("markers", "versioned", "1.0.0", map[string]any{"dependsOn": map[string]any{c.root + "/common:2": map[string]any{"value": "version-two"}}})
	c.feature("markers", "soft", "1.0.0", map[string]any{"installsAfter": []string{c.ref("left")}})
	c.feature("markers", "cycle-a", "1.0.0", map[string]any{"dependsOn": map[string]any{c.ref("cycle-b"): map[string]any{}}})
	c.feature("markers", "cycle-b", "1.0.0", map[string]any{"dependsOn": map[string]any{c.ref("cycle-a"): map[string]any{}}})
	c.feature("markers", "soft-a", "1.0.0", map[string]any{"installsAfter": []string{c.ref("soft-b")}})
	c.feature("markers", "soft-b", "1.0.0", map[string]any{"installsAfter": []string{c.ref("soft-a")}})
	c.Publish("markers", c.Path("markers"), "native-proof")
	c.feature("second-version", "common", "2.0.0", map[string]any{"options": map[string]any{
		"marker": map[string]any{"type": "string", "default": "common-v2"},
		"value":  map[string]any{"type": "string", "default": "default"},
	}})

	c.Publish("second-version", c.Path("second-version"), "native-proof")

	for _, id := range []string{"common", "extra", "left", "right", "different", "versioned", "soft", "cycle-a", "cycle-b", "soft-a", "soft-b"} {
		c.Run("identity-"+id, "devcontainer", "features", "info", "manifest", c.ref(id), "--output-format", "json")
	}

	c.Run("identity-common-v2", "devcontainer", "features", "info", "manifest", c.root+"/common:2", "--output-format", "json")
}

func (parent *campaign) graph(t *testing.T) {
	c := parent.with(t)
	selections := map[string]any{c.ref("left"): map[string]any{}, c.ref("right"): map[string]any{},
		c.ref("different"): map[string]any{}, c.ref("versioned"): map[string]any{}, c.ref("soft"): map[string]any{}}
	want := []string{"common:shared", "common:distinct", "common-v2:version-two", "left:default", "right:default", "different:default", "versioned:default", "soft:default"}
	var observations [][]string

	for _, mode := range []string{"direct", "wrapped"} {
		project := c.project("graph-"+mode, map[string]any{})
		profile := c.profile("graph-"+mode, selections)
		c.protect("graph-"+mode, project, profile)
		program := "devcontainer"
		additional, err := json.Marshal(selections)

		labtest.Must(t, err)
		args := []string{"--additional-features", string(additional)}

		if mode == "wrapped" {
			program = c.binary
			args = []string{"--overlay", profile}
		}

		id := c.start("graph-"+mode, program, project, args...)
		installed := c.markers("graph-"+mode, id)
		observations = append(observations, installed)
		sorted := slices.Clone(installed)
		expected := slices.Clone(want)
		slices.Sort(sorted)
		slices.Sort(expected)
		c.Equal(sorted, expected)

		for _, edge := range [][2]string{{"common:shared", "left:default"}, {"common:shared", "right:default"},
			{"common:distinct", "different:default"}, {"common-v2:version-two", "versioned:default"}, {"left:default", "soft:default"}} {
			if slices.Index(installed, edge[0]) >= slices.Index(installed, edge[1]) {
				t.Fatalf("native ordering edge %v violated: %v", edge, installed)
			}
		}

		if mode == "wrapped" {
			c.Run("reuse-stop", "podman", "stop", id)
			reused := c.start("reuse", program, project, args...)
			c.Equal(reused, id)
			c.Equal(c.markers("reuse", reused), installed)
		}
	}

	c.Equal(observations[0], observations[1])

	for _, kind := range []string{"cycle", "soft"} {
		for _, mode := range []string{"direct", "wrapped"} {
			name := kind + "-" + mode
			project := c.project(name, map[string]any{})
			features := map[string]any{c.ref(kind + "-a"): map[string]any{}, c.ref(kind + "-b"): map[string]any{}}
			profile := c.profile(name, features)
			program := "devcontainer"
			additional, err := json.Marshal(features)

			labtest.Must(t, err)
			args := []string{"build", "--workspace-folder", project, "--docker-path", "podman", "--docker-compose-path", "/usr/bin/false", "--buildkit=never", "--additional-features", string(additional)}

			if mode == "wrapped" {
				program = c.binary
				args = append(args[:len(args)-2], "--overlay", profile)
			}

			c.protect(name, project, profile)
			out, diagnostics, runErr := c.Command(labtest.Context(), name, program, args...)

			if runErr == nil {
				t.Fatalf("%s cycle falsely succeeded: %s", name, out)
			}

			c.Contains(strings.ToLower(out+diagnostics), "circular")
			c.Equal(strings.Contains(out, `"outcome":"success"`), false)
		}
	}
}
