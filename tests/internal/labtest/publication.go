package labtest

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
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
	ContainerID        string
	EffectiveWorkspace string
	EffectiveConfig    string
	Reused             bool
}

func (l *Lab) Up(binary, phase, project, profile string) NativeResult {
	l.T.Helper()

	result, err := l.observeUp(binary, phase, project, profile)

	Must(l.T, err)
	l.T.Logf("%s target=%s effective=%s reused=%t", phase, result.ContainerID, result.EffectiveWorkspace, result.Reused)
	return result
}

// Observe engine identity before and after up; stdout belongs to the native CLI.
func (l *Lab) observeUp(binary, phase, project, profile string) (NativeResult, error) {
	project, err := filepath.EvalSymlinks(project)

	if err != nil {
		return NativeResult{}, err
	}

	profile, err = filepath.EvalSymlinks(profile)

	if err != nil {
		return NativeResult{}, err
	}

	sourceConfig := filepath.Join(project, ".devcontainer/devcontainer.json")
	before, err := l.observedTarget(phase+"-before", project, sourceConfig)

	if err != nil {
		return NativeResult{}, err
	}

	// Explicit selectors bind this consumer to its owned project and ordinary definition.
	arguments := []string{"up", "--workspace-folder", project, "--config", sourceConfig, "--overlay", profile}
	file, err := os.OpenFile(l.Path("native-arguments.txt"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)

	Must(l.T, err)

	_, err = fmt.Fprintf(file, "%q %q\n", binary, arguments)

	Must(l.T, err)
	Must(l.T, file.Close())

	var native struct {
		Outcome     string `json:"outcome"`
		ContainerID string `json:"containerId"`
	}

	if err := json.Unmarshal([]byte(l.Run(phase, binary, arguments...)), &native); err != nil {
		return NativeResult{}, fmt.Errorf("%s: decode native up: %w", phase, err)
	}

	if native.Outcome != "success" || !exactContainerID(native.ContainerID) {
		return NativeResult{}, fmt.Errorf("%s: missing successful exact native target identity", phase)
	}

	after, err := l.observedTarget(phase+"-after", project, sourceConfig)

	if err != nil {
		return NativeResult{}, err
	}

	if after.ContainerID != native.ContainerID {
		return NativeResult{}, fmt.Errorf("%s: native target does not match observed target", phase)
	}

	if before.ContainerID != "" {
		if before != after {
			return NativeResult{}, fmt.Errorf("%s: existing target/effective identity changed instead of reuse", phase)
		}

		after.Reused = true
	}

	return after, nil
}

func exactContainerID(id string) bool {
	_, err := hex.DecodeString(id)
	return len(id) == 64 && err == nil && strings.ToLower(id) == id
}

func (l *Lab) observedTarget(phase, project, sourceConfig string) (NativeResult, error) {
	ids := strings.Fields(l.Run(phase+"-select", "podman", "ps", "-aq", "--no-trunc",
		"--filter", "label=devcontainer.local_folder="+project, "--filter", "label=devcontainer.config_file="+sourceConfig))

	if len(ids) == 0 {
		return NativeResult{}, nil
	}

	if len(ids) != 1 || !exactContainerID(ids[0]) {
		return NativeResult{}, fmt.Errorf("%s: ambiguous or inexact observed target identity", phase)
	}

	var containers []Container

	if err := json.Unmarshal([]byte(l.Run(phase+"-inspect", "podman", "inspect", ids[0])), &containers); err != nil {
		return NativeResult{}, fmt.Errorf("%s: decode target inspection: %w", phase, err)
	}

	if len(containers) != 1 || containers[0].ID != ids[0] {
		return NativeResult{}, fmt.Errorf("%s: inspection does not match exact target identity", phase)
	}

	container := containers[0]
	labels := container.Config.Labels
	workspace := labels["devcorator.effective"]
	config := labels["devcorator.effective-config"]

	if labels["devcontainer.local_folder"] != project || labels["devcontainer.config_file"] != sourceConfig ||
		container.Config.User != "nonroot" || !filepath.IsAbs(workspace) || filepath.Clean(workspace) != workspace ||
		!strings.HasPrefix(workspace, l.Path("tmp")+string(filepath.Separator)) ||
		config != filepath.Join(workspace, ".devcontainer", "devcontainer.json") {
		return NativeResult{}, fmt.Errorf("%s: missing or contradictory owned target/effective identity", phase)
	}

	mounted := false

	for _, mount := range container.Mounts {
		mounted = mounted || mount.Source == project && mount.Destination == project
	}

	if !mounted {
		return NativeResult{}, fmt.Errorf("%s: target lacks exact source workspace mount", phase)
	}

	return NativeResult{ContainerID: container.ID, EffectiveWorkspace: workspace, EffectiveConfig: config}, nil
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

// ProfileCleanup selects only this invocation's owned project definition; exact IDs are logged.
// It also catches a target created just before a failed native response.
func (l *Lab) ProfileCleanup(project, image string) {
	l.T.Helper()

	sourceConfig := filepath.Join(project, ".devcontainer/devcontainer.json")
	ids := strings.Fields(l.Cleanup("podman", "ps", "-aq", "--no-trunc",
		"--filter", "label=devcontainer.local_folder="+project, "--filter", "label=devcontainer.config_file="+sourceConfig))

	for _, id := range ids {
		if !exactContainerID(id) {
			l.T.Errorf("refusing to remove inexact target %q", id)
			continue
		}

		l.Cleanup("podman", "rm", "-f", id)
		l.Equal(l.Cleanup("podman", "ps", "-aq", "--no-trunc", "--filter", "id="+id), "")
		l.T.Logf("owned target removed: %s", id)
	}

	l.Cleanup("podman", "image", "untag", image, image)
}
