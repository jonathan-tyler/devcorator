package publication_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/jonathan-tyler/devcorator/tests/internal/labtest"
)

func TestMain(m *testing.M) { labtest.Main(m) }

func TestPublicationAndTrust(t *testing.T) {
	l := labtest.Open(t, os.Getenv("FEATURE_OUTPUT"), os.Getenv("FEATURE_OWNER"))

	l.Write("publication-registry-auth.json", []byte("{}\n"), 0600)
	l.Setenv("REGISTRY_AUTH_FILE", l.Path("publication-registry-auth.json"))
	l.ProtectRepository()
	l.CheckCLIVersion()

	provider := l.Path("podman-provider")

	l.Copy(filepath.Join(l.Repo, "components/overlayprofiles/internal/infrastructure/podman-provider.sh"), provider)
	labtest.Must(t, os.Chmod(provider, 0700))
	l.Run("base-pull", "podman", "pull", labtest.Base)

	sentinel := strings.TrimSpace(l.Run("sentinel-create", "podman", "create", "--name", l.Owner+"-publication-sentinel", "--label", "devcorator.test-consumer="+l.Owner, labtest.Base))

	t.Logf("publication preservation sentinel=%s", sentinel)

	t.Cleanup(func() {
		l.Equal(l.Cleanup("podman", "inspect", "--format", "{{.State.Status}}", sentinel), "created")
		l.Cleanup("podman", "image", "exists", labtest.Base)
		l.Cleanup("podman", "rm", sentinel)
	})

	source := l.Path("feature")

	l.Copy(filepath.Join(l.Repo, "tests/publication/feature"), source)

	observe := func(t *testing.T, phase, version, expected string) labtest.Manifest {
		t.Helper()
		l := l.With(t)
		manifest := l.Resolve(phase, "synthetic/greeting")
		metadata := labtest.Decode[map[string]any](t, []byte(manifest.Manifest.Annotations["dev.containers.metadata"]))
		l.Equal(metadata["version"], version)
		l.Equal(strings.TrimSpace(string(l.ArchiveFile(phase+".tgz", "message.txt"))), expected)

		workspace := l.Path(phase + "/target-project")

		l.Copy(filepath.Join(l.Repo, "tests/publication/fixture/target-project"), workspace)

		configPath := filepath.Join(workspace, ".devcontainer/devcontainer.json")
		data, err := os.ReadFile(configPath)

		labtest.Must(t, err)

		config := labtest.Decode[map[string]any](t, data)
		ref := os.Getenv("FEATURE_REGISTRY") + "/synthetic/greeting:1"
		config["features"] = map[string]any{ref: map[string]any{}}

		if phase == "new" {
			delete(config, "name")
		}

		data, err = json.MarshalIndent(config, "", "  ")

		labtest.Must(t, err)
		labtest.Must(t, os.WriteFile(configPath, append([]byte("// Native JSONC Feature profile.\n"), data...), 0600))

		tag := "localhost/" + l.Owner + "-" + phase + ":latest"

		t.Cleanup(func() { l.Cleanup("podman", "image", "untag", tag) })
		l.Run(phase+"-build", "devcontainer", "build", "--workspace-folder", workspace, "--buildkit=never", "--docker-path", provider, "--docker-compose-path", "/usr/bin/false", "--image-name", tag)
		lock, err := os.ReadFile(filepath.Join(workspace, ".devcontainer/devcontainer-lock.json"))

		labtest.Must(t, err)

		entries := labtest.Decode[struct {
			Features map[string]struct{ Integrity string }
		}](t, lock)
		l.Equal(entries.Features[ref].Integrity, strings.Split(manifest.CanonicalID, "@")[1])

		id := strings.TrimSpace(l.Run(phase+"-create", "podman", "create", "--name", l.Owner+"-"+phase+"-payload", "--label", "devcorator.test-consumer="+l.Owner, "--network", "none", "--read-only", "--cpus=1", "--memory=128m", "--pids-limit=64", "--security-opt=no-new-privileges", "--user", "65532:65532", "--entrypoint", "/bin/cat", tag, "/usr/local/share/devcorator-publication/message.txt"))
		t.Cleanup(func() { l.Cleanup("podman", "rm", "-f", id) })
		l.Equal(strings.TrimSpace(l.Run(phase+"-runtime", "podman", "start", "--attach", id)), expected)
		l.Equal(strings.TrimSpace(l.Run(phase+"-exit", "podman", "inspect", "--format", "{{.State.ExitCode}}", id)), "0")
		return manifest
	}

	var old, updated labtest.Manifest

	if !t.Run("InitialRelease", func(t *testing.T) {
		l := l.With(t)
		l.Publish("old", source, "synthetic")
		old = observe(t, "old", "1.0.0", "Hello from the first revision.")
	}) {
		return
	}

	if !t.Run("MajorAdvancesButOldReleaseIsImmutable", func(t *testing.T) {
		l := l.With(t)
		changeVersion(l, "feature/devcontainer-feature.json", "1.1.0")
		l.Write("feature/message.txt", []byte("Hello from the changed revision.\n"), 0600)
		l.Publish("new", source, "synthetic")
		updated = observe(t, "new", "1.1.0", "Hello from the changed revision.")

		if old.CanonicalID == updated.CanonicalID {
			t.Fatal("major channel did not advance")
		}

		data := l.Run("old-after-update", "devcontainer", "features", "info", "manifest", os.Getenv("FEATURE_REGISTRY")+"/synthetic/greeting:1.0.0", "--output-format", "json")
		l.Equal(labtest.Decode[labtest.Manifest](t, []byte(data)), old)
	}) {
		return
	}

	if !t.Run("MissingTrustRejectsResolutionAndPublication", func(t *testing.T) {
		l := l.With(t)
		untrusted := *l
		untrusted.Setenv("NODE_EXTRA_CA_CERTS", "")
		ref := os.Getenv("FEATURE_REGISTRY") + "/synthetic/greeting:1"
		certificateError := regexp.MustCompile(`(?i)certificate|self.signed|issuer`)
		reject := func(phase string, args ...string) {
			out, log, err := untrusted.Command(t.Context(), phase, "devcontainer", args...)

			if err == nil || !certificateError.MatchString(out+log) {
				t.Fatalf("%s: expected Node certificate rejection; inspect output", phase)
			}
		}

		reject("rejected-trust", "features", "info", "manifest", ref, "--output-format", "json")
		changeVersion(l, "feature/devcontainer-feature.json", "1.2.0")
		l.Write("feature/message.txt", []byte("This revision must never be published.\n"), 0600)
		reject("rejected-publish", "features", "publish", source, "--registry", os.Getenv("FEATURE_REGISTRY"), "--namespace", "synthetic")
		after := l.Resolve("after-rejected-publish", "synthetic/greeting")
		l.Equal(after, updated)
		code := l.Run("rejected-version", "curl", "--silent", "--show-error", "--cacert", os.Getenv("FEATURE_CA"), "--output", l.Path("rejected-version-body.json"), "--write-out", "%{http_code}", "https://"+os.Getenv("FEATURE_REGISTRY")+"/v2/synthetic/greeting/manifests/1.2.0")
		l.Equal(code, "404")
	}) {
		return
	}

	if os.Getenv("FEATURE_SERVER_ID") != "" {
		t.Run("FilesystemRegistryRestartKeepsInstallableContent", func(t *testing.T) {
			l := l.With(t)

			restartRegistry(l, os.Getenv("FEATURE_SERVER_ID"), os.Getenv("FEATURE_VOLUME"))

			after := observe(t, "restarted", "1.1.0", "Hello from the changed revision.")
			l.Equal(after, updated)
		})
	}
}

func restartRegistry(l *labtest.Lab, id, volume string) {
	l.T.Helper()
	l.Equal(len(id), 64)
	l.Equal(volume, l.Owner+"-data")

	type registry struct {
		ID    string
		State struct{ StartedAt string }
		labtest.Container
	}

	inspect := func(phase string) registry {
		// The exact container and volume are supplied by the owning host fixture.
		format := `{{.Id}} {{index .Config.Labels "devcorator.publication"}} {{range .Mounts}}{{if eq .Destination "/var/lib/registry"}}{{.Name}}:{{.Type}}:{{.RW}}{{end}}{{end}}`
		l.Equal(strings.TrimSpace(l.Run(phase+"-mount", "podman", "container", "inspect", "--format", format, id)), id+" "+l.Owner+" "+volume+":volume:true")
		l.Equal(strings.TrimSpace(l.Run(phase+"-volume", "podman", "volume", "inspect", "--format", `{{.Driver}} {{index .Labels "devcorator.publication"}}`, volume)), "local "+l.Owner)
		inspected := labtest.Decode[[]registry](l.T, []byte(l.Run(phase+"-registry", "podman", "container", "inspect", id)))

		l.Equal(len(inspected), 1)
		l.Equal(inspected[0].ID, id)
		return inspected[0]
	}

	before := inspect("before-restart")

	l.Run("restart-registry", "podman", "restart", id)
	after := inspect("after-restart")

	if after.State.StartedAt == before.State.StartedAt {
		l.T.Fatal("owned registry did not restart")
	}

	l.Run("restarted-readiness", "curl", "--fail", "--silent", "--show-error", "--retry", "10", "--retry-connrefused", "--retry-delay", "1",
		"--cacert", os.Getenv("FEATURE_CA"), "https://"+os.Getenv("FEATURE_REGISTRY")+"/v2/")
}

func changeVersion(l *labtest.Lab, name, version string) {
	metadata := labtest.Decode[map[string]any](l.T, l.Read(name))
	metadata["version"] = version
	l.JSON(name, metadata)
}
