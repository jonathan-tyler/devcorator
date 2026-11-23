package nativecli_test

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"encoding/pem"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/jonathan-tyler/devcorator/tests/internal/labtest"
)

// HTTPS references need no registry service or published OCI fixture.
func TestNativeReferences(t *testing.T) {
	c := openCampaign(t, "native-references")

	c.nativeReferences(t)
}

// The server lives in the lab process: native downloads use loopback, not an external service.
func (c *campaign) referenceServer() (string, func() int) {
	c.referenceFeature("https-feature", "https", "archive-source", nil)

	var payload bytes.Buffer
	compressed := gzip.NewWriter(&payload)
	archive := tar.NewWriter(compressed)

	for _, name := range []string{"devcontainer-feature.json", "install.sh", "resource.txt"} {
		data := c.Read("https-feature/" + name)

		labtest.Must(c.T, archive.WriteHeader(&tar.Header{Name: name, Mode: 0755, Size: int64(len(data))}))

		_, err := archive.Write(data)

		labtest.Must(c.T, err)
	}

	labtest.Must(c.T, archive.Close())
	labtest.Must(c.T, compressed.Close())
	c.Write("https-feature.tgz", payload.Bytes(), 0600)

	var mutex sync.Mutex
	var requests []string
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mutex.Lock()
		requests = append(requests, r.Method+" "+r.URL.RequestURI())
		mutex.Unlock()

		if r.URL.Path != "/devcontainer-feature-https.tgz" {
			http.NotFound(w, r)
			return
		}

		w.Header().Set("Content-Type", "application/gzip")
		_, _ = w.Write(payload.Bytes())
	}))

	certificate := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})
	c.Write("reference-ca.pem", certificate, 0600)
	c.Setenv("NODE_EXTRA_CA_CERTS", c.Path("reference-ca.pem"))
	c.JSON("reference-endpoint.json", map[string]any{
		"origin": server.URL, "trust": "NODE_EXTRA_CA_CERTS in test child processes only",
		"archiveDigest": labtest.Digest(payload.Bytes()), "owner": c.Owner,
	})

	c.T.Cleanup(func() {
		server.Close()
		mutex.Lock()

		defer mutex.Unlock()

		c.JSON("reference-requests.json", requests)
	})

	return server.URL, func() int {
		mutex.Lock()

		defer mutex.Unlock()

		return len(requests)
	}
}

func (c *campaign) referenceFeature(directory, marker, resource string, extra map[string]any) {
	definition := map[string]any{
		"id": marker, "name": "Synthetic resource " + marker, "version": "1.0.0",
		"options": map[string]any{
			"marker": map[string]any{"type": "string", "default": marker},
			"value":  map[string]any{"type": "string", "default": "default"},
		},
	}

	for key, value := range extra {
		definition[key] = value
	}

	c.JSON(directory+"/devcontainer-feature.json", definition)
	c.Copy(filepath.Join(c.Repo, "tests/native-cli/fixture/install-resource.sh"), c.Path(directory+"/install.sh"))
	labtest.Must(c.T, os.Chmod(c.Path(directory+"/install.sh"), 0755))
	c.Write(directory+"/resource.txt", []byte(resource+"\n"), 0600)
}

func featureJSON(t *testing.T, features map[string]any) string {
	t.Helper()

	data, err := json.Marshal(features)

	labtest.Must(t, err)
	return string(data)
}

func (parent *campaign) nativeReferences(t *testing.T) {
	c := parent.with(t)
	origin, requestCount := c.referenceServer()
	reference := origin + "/devcontainer-feature-https.tgz"
	c.protect("reference-settings", c.Path("settings"), c.Path("docker"), c.Path("registry-auth.json"))

	for _, source := range []string{"project", "profile", "additional"} {
		t.Run(source, func(t *testing.T) {
			c := c.with(t)

			var observed [][]string

			for _, mode := range []string{"direct", "wrapped"} {
				name := "reference-" + source + "-" + mode
				projectFeatures := map[string]any{"./local": map[string]any{}}
				profileFeatures := map[string]any{"./local": map[string]any{}, "./support": map[string]any{}}
				additionalFeatures := map[string]any{"./additional": map[string]any{}}
				selected := map[string]map[string]any{"project": projectFeatures, "profile": profileFeatures, "additional": additionalFeatures}

				selected[source][reference] = map[string]any{"value": "chosen"}

				if source == "project" {
					profileFeatures[reference] = map[string]any{"value": "losing-overlay"}
				}

				project := c.project(name, projectFeatures)
				profile := c.profile(name, profileFeatures)
				configRoot := name + " project/.devcontainer/"
				profileRoot := name + " profile/"
				c.referenceFeature(configRoot+"local", "project-local", "project-source", nil)
				c.referenceFeature(configRoot+"additional", "additional-local", "additional-source", nil)
				c.referenceFeature(profileRoot+"support", "support", "profile-support-source", nil)
				c.referenceFeature(profileRoot+"local", "profile-local", "profile-source", map[string]any{"installsAfter": []string{"./support"}})
				c.Write(profileRoot+"runtime-input/payload", []byte("runtime-source\n"), 0600)

				mounts := []string{"type=bind,source=" + profile + "/runtime-input,target=/reference-input,readonly"}

				c.JSON(profileRoot+"devcontainer.json", map[string]any{
					"features": profileFeatures, "mounts": mounts,
				})

				program := c.binary
				options := []string{"--profile", relative(t, c.Repo, profile), "--additional-features", featureJSON(t, additionalFeatures)}

				if mode == "direct" {
					// Native has no profile flag. Author the equivalent local selection at its own config root.
					c.referenceFeature(configRoot+"native-profile", "profile-local", "profile-source", map[string]any{"installsAfter": []string{"./native-support"}})
					c.referenceFeature(configRoot+"native-support", "support", "profile-support-source", nil)
					additionalFeatures["./native-profile"] = map[string]any{}
					additionalFeatures["./native-support"] = map[string]any{}

					if source == "profile" {
						additionalFeatures[reference] = map[string]any{"value": "chosen"}
					}

					program = "devcontainer"
					options = []string{"--additional-features", featureJSON(t, additionalFeatures)}
					config := labtest.Decode[map[string]any](t, c.Read(configRoot+"devcontainer.json"))
					config["mounts"] = mounts

					c.JSON(configRoot+"devcontainer.json", config)
				}

				c.protect(name, project, profile)

				before := requestCount()
				id := c.start(name, program, project, options...)
				installed := strings.Fields(c.Run(name+"-resources", "podman", "exec", id, "cat", "/usr/local/share/native-reference-markers"))
				want := []string{"https:chosen:archive-source", "project-local:default:project-source", "additional-local:default:additional-source",
					"support:default:profile-support-source", "profile-local:default:profile-source"}

				c.Equal(requestCount() > before, true)
				c.Equal(slices.Index(installed, "support:default:profile-support-source") < slices.Index(installed, "profile-local:default:profile-source"), true)
				slices.Sort(installed)
				slices.Sort(want)
				c.Equal(installed, want)
				observed = append(observed, installed)
				c.Equal(strings.TrimSpace(c.Run(name+"-runtime-input", "podman", "exec", id, "cat", "/reference-input/payload")), "runtime-source")

				inspected := labtest.Decode[[]struct {
					Mounts []struct {
						Source, Destination, Type string
						RW                        bool
					}
				}](t, []byte(c.Run(name+"-mounts", "podman", "inspect", id)))

				found := false

				for _, mount := range inspected[0].Mounts {
					if mount.Destination == "/reference-input" {
						c.Equal(mount.Source, profile+"/runtime-input")
						c.Equal(mount.Type, "bind")
						c.Equal(mount.RW, false)
						found = true
					}
				}

				c.Equal(found, true)
				_, denial, err := c.Command(labtest.Context(), name+"-runtime-readonly", "podman", "exec", id,
					"sh", "-c", "printf changed > /reference-input/payload")

				c.Equal(err != nil, true)
				c.Contains(denial, "Read-only file system")

				if source == "project" && mode == "wrapped" {
					c.Contains(string(c.Read(name+".log")), "Warning: project options win")
				}

				c.Run(name+"-stop", "podman", "stop", id)

				if source == "project" && mode == "wrapped" {
					reusedProfile := c.Path(name + " reuse profile")

					c.Copy(profile, reusedProfile)
					c.JSON(name+" reuse profile/devcontainer.json", map[string]any{
						"features": profileFeatures,
						"mounts": append(append([]string{}, mounts...),
							"type=bind,source="+profile+"/runtime-input,target=/reference-new,readonly"),
					})
					c.protect(name+"-reuse", reusedProfile)

					reused := c.start(name+"-reuse", c.binary, project,
						"--profile", reusedProfile, "--additional-features", featureJSON(t, additionalFeatures))

					c.Equal(reused, id)
					c.Contains(string(c.Read(name+"-reuse.log")), "runtime mounts are not updated")
					c.Run(name+"-reuse-no-retrofit", "podman", "exec", id, "test", "!", "-e", "/reference-new/payload")

					retained := strings.Fields(c.Run(name+"-reuse-resources", "podman", "exec", id, "cat", "/usr/local/share/native-reference-markers"))

					slices.Sort(retained)
					c.Equal(retained, want)
					c.Run(name+"-reuse-stop", "podman", "stop", id)
				}
			}

			c.Equal(observed[0], observed[1])
		})
	}

	t.Run("Rejection", func(t *testing.T) { c.with(t).rejectReferences(origin, requestCount) })
}

func (c *campaign) rejectReferences(origin string, requestCount func() int) {
	project := c.project("reference-rejection", map[string]any{})
	profile := c.profile("reference-rejection", map[string]any{})
	c.protect("reference-rejection", project, profile)
	beforeSubjects := c.Run("reference-rejection-subjects-before", "podman", "ps", "-aq", "--no-trunc")
	beforeImages := c.Run("reference-rejection-images-before", "podman", "images", "-aq", "--no-trunc")

	for index, reference := range []string{origin + "/not-an-archive", origin + "/devcontainer-feature-missing.tgz"} {
		var codes []int

		for _, mode := range []string{"direct", "wrapped"} {
			name := "reference-invalid-" + mode + "-" + string(rune('a'+index))
			program := "devcontainer"
			args := []string{"build", "--workspace-folder", project, "--docker-path", "podman", "--docker-compose-path", "/usr/bin/false",
				"--buildkit=never", "--additional-features", featureJSON(c.T, map[string]any{reference: map[string]any{}})}

			if mode == "wrapped" {
				program = c.binary
				args = append(args, "--profile", profile)
			}

			beforeRequests := requestCount()
			out, diagnostics, err := c.Command(labtest.Context(), name, program, args...)

			var exit *exec.ExitError

			if !errors.As(err, &exit) {
				c.T.Fatalf("expected native rejection, got %v: %s", err, out)
			}

			codes = append(codes, exit.ExitCode())
			c.Equal(labtest.Decode[map[string]any](c.T, []byte(out))["outcome"], "error")
			c.Contains(out+diagnostics, reference)
			c.Equal(strings.Contains(out+diagnostics, "Warning: project options win"), false)
			c.Equal(requestCount() > beforeRequests, index == 1)
		}

		c.Equal(codes[0], codes[1])
	}

	beforeRequests := requestCount()
	reference := origin + "/devcontainer-feature-https.tgz"
	c.Reject("reference-conflict", "conflicting", c.binary, "build", "--workspace-folder", project, "--profile", profile,
		"--additional-features", featureJSON(c.T, map[string]any{reference: map[string]any{"value": "one"}}),
		"--additional-features", featureJSON(c.T, map[string]any{reference: map[string]any{"value": "two"}}))
	c.Equal(requestCount(), beforeRequests)
	c.Equal(c.Run("reference-rejection-subjects-after", "podman", "ps", "-aq", "--no-trunc"), beforeSubjects)
	c.Equal(c.Run("reference-rejection-images-after", "podman", "images", "-aq", "--no-trunc"), beforeImages)
}
