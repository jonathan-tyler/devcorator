package labtest

import (
	"fmt"
	"os"
	"strings"
)

type Manifest struct {
	CanonicalID string `json:"canonicalId"`
	Manifest    struct {
		Layers []struct {
			Digest string `json:"digest"`
		} `json:"layers"`
		Annotations map[string]string `json:"annotations"`
	} `json:"manifest"`
}

func (l *Lab) Publish(phase, source, namespace string) {
	l.T.Helper()
	l.Run(phase+"-package", "devcontainer", "features", "package", source, "--output-folder", l.Path("packages/"+phase))
	l.Run(phase+"-publish", "devcontainer", "features", "publish", source, "--registry", os.Getenv("FEATURE_REGISTRY"), "--namespace", namespace)
}

func (l *Lab) Resolve(phase, feature string) Manifest {
	l.T.Helper()

	registry := os.Getenv("FEATURE_REGISTRY")
	ref := registry + "/" + feature + ":1"
	data := l.Run(phase+"-cli", "devcontainer", "features", "info", "manifest", ref, "--output-format", "json")
	manifest := Decode[Manifest](l.T, []byte(data))

	l.Equal(len(manifest.Manifest.Layers), 1)

	manifestBytes := l.Run(phase+"-manifest", "curl", "--fail", "--silent", "--show-error", "--cacert", os.Getenv("FEATURE_CA"), "-H", "Accept: application/vnd.oci.image.manifest.v1+json", "https://"+registry+"/v2/"+feature+"/manifests/1")

	l.Equal(manifest.CanonicalID, registry+"/"+feature+"@"+Digest([]byte(manifestBytes)))

	layer := manifest.Manifest.Layers[0].Digest

	l.Run(phase+"-download", "curl", "--fail", "--silent", "--show-error", "--cacert", os.Getenv("FEATURE_CA"), "--output", l.Path(phase+".tgz"), "https://"+registry+"/v2/"+feature+"/blobs/"+layer)
	l.Equal(Digest(l.Read(phase+".tgz")), layer)
	l.T.Logf("%s immutable=%s payload=%s", phase, manifest.CanonicalID, layer)
	return manifest
}

type NativeResult struct {
	ContainerID        string `json:"containerId"`
	EffectiveWorkspace string `json:"effectiveWorkspace"`
	EffectiveConfig    string `json:"effectiveConfig"`
	Reused             bool   `json:"reused"`
}

func (l *Lab) Up(binary, phase, project, profile string) NativeResult {
	l.T.Helper()

	arguments := []string{"up", "--workspace-folder", project, "--profile", profile}
	file, err := os.OpenFile(l.Path("native-arguments.txt"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)

	Must(l.T, err)

	_, err = fmt.Fprintf(file, "%q %q\n", binary, arguments)

	Must(l.T, err)
	Must(l.T, file.Close())

	result := Decode[NativeResult](l.T, []byte(l.Run(phase, binary, arguments...)))

	if len(result.ContainerID) != 64 || !strings.HasPrefix(result.EffectiveWorkspace, l.Path("tmp")+"/") {
		l.T.Fatalf("%s: missing exact target/effective workspace identity", phase)
	}

	l.T.Logf("%s target=%s effective=%s reused=%t", phase, result.ContainerID, result.EffectiveWorkspace, result.Reused)
	return result
}

type Container struct {
	ID     string `json:"Id"`
	Image  string
	Config struct {
		User   string
		Labels map[string]string
	}
	Mounts []struct{ Source, Destination string }
}

func (l *Lab) Target(phase, id, workspace string) Container {
	l.T.Helper()

	values := Decode[[]Container](l.T, []byte(l.Run(phase+"-inspect", "podman", "inspect", id)))

	l.Equal(len(values), 1)

	container := values[0]

	l.Equal(container.ID, id)
	l.Equal(container.Config.User, "nonroot")

	mounted := false

	for _, mount := range container.Mounts {
		mounted = mounted || mount.Source == workspace && mount.Destination == workspace
	}

	l.Equal(mounted, true)
	return container
}

// ProfileCleanup selects only this invocation's unique synthetic profile; exact IDs are logged.
// It also catches a target created just before a failed native response.
func (l *Lab) ProfileCleanup(profile, image string) {
	l.T.Helper()

	ids := strings.Fields(l.Cleanup("podman", "ps", "-aq", "--no-trunc", "--filter", "label=devcorator.profile="+profile))

	for _, id := range ids {
		l.Cleanup("podman", "rm", "-f", id)
		l.Equal(l.Cleanup("podman", "ps", "-aq", "--no-trunc", "--filter", "id="+id), "")
		l.T.Logf("owned target removed: %s", id)
	}

	l.Cleanup("podman", "image", "untag", image)
}
