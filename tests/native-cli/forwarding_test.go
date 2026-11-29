package nativecli_test

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jonathan-tyler/devcorator/tests/internal/labtest"
)

func relative(t *testing.T, repo, path string) string {
	t.Helper()

	value, err := filepath.Rel(repo, path)

	labtest.Must(t, err)
	return "./" + value
}

func (parent *campaign) forwarding(t *testing.T) {
	c := parent.with(t)
	project := c.project("forward", map[string]any{})
	c.protect("forward", project)
	id := c.start("forward-target", "devcontainer", project)
	workspace := relative(t, c.Repo, project)
	var configurations []string

	for _, program := range []string{"devcontainer", c.binary} {
		mode := "direct"

		if program == c.binary {
			mode = "wrapped"
		}

		configurations = append(configurations, c.Run(mode+"-configuration", program, "read-configuration",
			"--workspace-folder", workspace, "--docker-path", "podman", "--docker-compose-path", "/usr/bin/false"))
		out, _, err := c.Command(labtest.Context(), mode+"-exec", program, "exec", "--workspace-folder", workspace,
			"--container-id", id, "--docker-path", "podman", "--docker-compose-path", "/usr/bin/false", "--",
			"sh", "-c", `printf '<%s>\n' "$@"; printf 'synthetic child stderr\n' >&2; exit 7`, "child",
			"two words", "", "a'b\"c", "--profile", "--auth-secret", "--docker-path", "--", "tail")

		var exit *exec.ExitError

		if !errors.As(err, &exit) || exit.ExitCode() != 7 {
			t.Fatalf("%s did not preserve delegated exit 7: %v", mode, err)
		}

		c.Equal(out, "<two words>\n<>\n<a'b\"c>\n<--profile>\n<--auth-secret>\n<--docker-path>\n<-->\n<tail>\n")
		c.Contains(string(c.Read(mode+"-exec.log")), "synthetic child stderr")
		c.Equal(strings.TrimSpace(c.Run(mode+"-cwd", program, "exec", "--workspace-folder", workspace,
			"--container-id", id, "--docker-path", "podman", "--docker-compose-path", "/usr/bin/false", "pwd")), project)
		c.Run(mode+"-feature-package", program, "features", "package", relative(t, c.Repo, c.Path("markers")),
			"--output-folder", relative(t, c.Repo, c.Path(mode+" feature packages")))
		c.Equal(string(c.ArchiveFile(mode+" feature packages/devcontainer-feature-common.tgz", "install.sh")),
			string(c.Read("markers/common/install.sh")))
		c.Run(mode+"-manifest", program, "features", "info", "manifest", c.ref("common"), "--output-format", "json")
	}

	c.Equal(configurations[0], configurations[1])
	c.Equal(string(c.Read("direct-manifest.json")), string(c.Read("wrapped-manifest.json")))
	c.JSON("templates/minimal/devcontainer-template.json", map[string]any{
		"id": "minimal", "name": "Synthetic minimal template", "description": "Local authoring proof", "version": "1.0.0", "options": map[string]any{},
	})

	c.JSON("templates/minimal/.devcontainer/devcontainer.json", map[string]any{"image": c.image})

	for _, mode := range []string{"direct", "wrapped"} {
		program := "devcontainer"

		if mode == "wrapped" {
			program = c.binary
		}

		namespace := "native-proof/" + mode + "-templates"
		c.Run(mode+"-template-publish", program, "templates", "publish", relative(t, c.Repo, c.Path("templates")),
			"--registry", os.Getenv("FEATURE_REGISTRY"), "--namespace", namespace)
		c.Run(mode+"-template-apply", program, "templates", "apply", "--template-id", os.Getenv("FEATURE_REGISTRY")+"/"+namespace+"/minimal:1",
			"--workspace-folder", relative(t, c.Repo, c.Path(mode+" template result")))
		c.Equal(string(c.Read(mode+" template result/.devcontainer/devcontainer.json")),
			string(c.Read("templates/minimal/.devcontainer/devcontainer.json")))
	}
}

func (parent *campaign) settings(t *testing.T) {
	c := parent.with(t)
	project := c.project("settings", map[string]any{})
	workspace := relative(t, c.Repo, project)
	t.Cleanup(func() { c.RemoveTrees("settings/devcorator", "caller tools", "synthetic home") })
	c.protect("settings-project", project)

	// The default provider basename is deliberately absent; image-only operations must not probe it.
	c.Run("default-settings", c.binary, "read-configuration", "--workspace-folder", workspace)
	_, err := os.Stat(c.Path("settings/devcorator/config.jsonc"))
	c.Equal(os.IsNotExist(err), true)
	engine, err := os.ReadFile(filepath.Join(c.Repo, "tests/native-cli/fixture/engine.sh"))

	labtest.Must(t, err)
	c.Write("settings/devcorator/tools/engine with spaces", engine, 0755)
	c.Write("caller tools/explicit engine", engine, 0755)
	c.Write("settings/devcorator/config.jsonc", []byte(`{
  // Paths with a filesystem component are relative to this settings directory.
  "dockerPath": "./tools/engine with spaces",
  "dockerComposePath": "./absent compose provider",
  "overlayProfilesDirectory": "./profiles with spaces",
}`), 0600)
	c.Setenv("ENGINE_OBSERVATIONS", c.Path("configured-engine.txt"))
	c.protect("settings-config", c.Path("settings/devcorator"), c.Path("caller tools"))
	c.Run("configured-settings", c.binary, "build", "--workspace-folder", workspace, "--buildkit=never")
	c.Contains(string(c.Read("configured-engine.txt")), c.Path("settings/devcorator/tools/engine with spaces"))
	c.Setenv("ENGINE_OBSERVATIONS", c.Path("explicit-engine.txt"))
	c.Run("explicit-settings", c.binary, "build", "--workspace-folder", workspace, "--buildkit=never",
		"--docker-path", relative(t, c.Repo, c.Path("caller tools/explicit engine")), "--docker-compose-path", "/usr/bin/false")
	c.Contains(string(c.Read("explicit-engine.txt")), "caller tools/explicit engine")
	c.Equal(strings.Contains(string(c.Read("explicit-engine.txt")), "settings/devcorator/tools"), false)
	c.Write("synthetic home/.config/devcorator/config.jsonc", []byte(`{"dockerPath":"podman","dockerComposePath":"/usr/bin/false"}`), 0600)
	c.Setenv("HOME", c.Path("synthetic home"))
	c.Setenv("XDG_CONFIG_HOME", "")
	c.protect("fallback-settings", c.Path("synthetic home"))
	c.Run("fallback-settings", c.binary, "read-configuration", "--workspace-folder", workspace)
}
