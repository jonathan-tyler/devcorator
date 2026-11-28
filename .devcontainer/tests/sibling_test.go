package environment_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

type containerIdentity struct {
	ID     string `json:"Id"`
	Image  string
	Mounts []struct{ Source, Destination string }
	Config struct{ Labels map[string]string }
}

func TestDevelopmentCLICreatesSiblingThroughHostEngine(t *testing.T) {
	testDevelopmentSibling(t)
}

func TestDevelopmentCLIHandlesDelayedEventSubscription(t *testing.T) {
	providerDir, err := filepath.Abs("fixtures/delayed-events")

	if err != nil {
		t.Fatal(err)
	}

	t.Setenv("PATH", providerDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	testDevelopmentSibling(t)
}

func testDevelopmentSibling(t *testing.T) {
	t.Helper()

	output := os.Getenv("DEV_TEST_OUTPUT")

	if !filepath.IsAbs(output) {
		t.Fatal("DEV_TEST_OUTPUT must name an owned absolute output directory beneath the checkout")
	}

	workspace, err := os.MkdirTemp(output, "sibling-")

	if err != nil {
		t.Fatal(err)
	}

	owner := os.Getenv("DEV_TEST_OWNER")

	if !regexp.MustCompile(`^devcorator-[a-zA-Z0-9][a-zA-Z0-9_.-]*$`).MatchString(owner) {
		t.Fatal("DEV_TEST_OWNER must name the host bootstrap's unique run")
	}

	owner += "-sibling"

	name := owner + "-child"
	baseImage := os.Getenv("DEV_TEST_BASE_IMAGE")

	if baseImage == "" {
		t.Fatal("DEV_TEST_BASE_IMAGE must identify the development image to preserve")
	}

	sentinel := command(t, "dev-podman", "create", "--label", "devcorator.sentinel="+owner, baseImage, "sleep", "infinity")
	t.Cleanup(func() { command(t, "dev-podman", "rm", sentinel) })
	t.Logf("Sibling subject: workspace=%s initial=absent owner=%s final=removed", workspace, owner)
	t.Setenv("DEV_UID", strconv.Itoa(os.Getuid()))
	t.Setenv("DEV_GID", strconv.Itoa(os.Getgid()))
	t.Setenv("DEV_SMOKE_ID", owner)
	t.Setenv("DEV_SMOKE_NAME", name)
	configDir := filepath.Join(workspace, ".devcontainer")

	if err := os.Mkdir(configDir, 0755); err != nil {
		t.Fatal(err)
	}

	for _, file := range []string{"Containerfile", "devcontainer.json", "verify.sh"} {
		data, err := os.ReadFile(filepath.Join("fixtures/sibling", file))

		if err != nil {
			t.Fatal(err)
		}

		destination := filepath.Join(configDir, file)

		if file == "verify.sh" {
			destination = filepath.Join(workspace, file)
		}

		if err := os.WriteFile(destination, data, 0644); err != nil {
			t.Fatal(err)
		}
	}

	if err := os.WriteFile(filepath.Join(workspace, "workspace-marker"), []byte(owner+"\n"), 0644); err != nil {
		t.Fatal(err)
	}

	// Register cleanup before building, including the failed-start branch.
	t.Cleanup(func() {
		ids := command(t, "dev-podman", "ps", "-aq", "--filter", "label=devcorator.smoke="+owner)

		for _, id := range strings.Fields(ids) {
			command(t, "dev-podman", "rm", "-f", id)
		}

		images := command(t, "dev-podman", "images", "-q", "--no-trunc", "--filter", "label=devcorator.fixture="+owner, "--filter", "dangling=false")

		for _, image := range strings.Fields(images) {
			command(t, "dev-podman", "image", "rm", "--no-prune", image)
		}

		if remaining := command(t, "dev-podman", "ps", "-aq", "--filter", "label=devcorator.smoke="+owner); remaining != "" {
			t.Errorf("owned sibling survived cleanup: %s", remaining)
		}

		if state := command(t, "dev-podman", "inspect", "--format", "{{.State.Status}}", sentinel); state != "created" {
			t.Errorf("sentinel changed state after fixture disposal: %s", state)
		}

		command(t, "dev-podman", "image", "exists", baseImage)
		t.Logf("CLEANUP: owned sibling/image removed; sentinel=%s preserved; shared development image retained", sentinel)
	})

	provider := []string{"--workspace-folder", workspace, "--docker-path", "dev-podman", "--docker-compose-path", "/usr/bin/false",
		"--id-label", "devcontainer.local_folder=" + workspace, "--id-label", "devcorator.smoke=" + owner,
		"--log-level", "trace"}

	started := time.Now().UTC().Format(time.RFC3339)
	up := command(t, "devcontainer", append([]string{"up"}, provider...)...)
	var result struct {
		ContainerID string `json:"containerId"`
	}

	if err := json.Unmarshal([]byte(up), &result); err != nil || result.ContainerID == "" {
		t.Fatalf("up response: %v %s", err, up)
	}

	inspection := command(t, "dev-podman", "inspect", name)
	var identities []containerIdentity

	if err := json.Unmarshal([]byte(inspection), &identities); err != nil || len(identities) != 1 {
		t.Fatalf("host-engine inspection through development socket: %v %s", err, inspection)
	}

	identity := identities[0]

	if identity.ID != result.ContainerID || identity.Config.Labels["devcorator.smoke"] != owner || len(identity.Mounts) != 1 || identity.Mounts[0].Source != workspace || identity.Mounts[0].Destination != workspace {
		t.Fatalf("host-engine identity/mount mismatch: %+v", identity)
	}

	proof, err := json.MarshalIndent(identity, "", "  ")

	if err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(workspace, "host-identity.json"), proof, 0644); err != nil {
		t.Fatal(err)
	}

	history := command(t, "dev-podman", "events", "--stream=false", "--format", "json",
		"--filter", "container="+identity.ID, "--filter", "event=start", "--since", started)
	var event struct{ ID string }

	if err := json.Unmarshal([]byte(history), &event); err != nil || event.ID != identity.ID {
		t.Fatalf("explicit event history: %v %s", err, history)
	}

	future := time.Now().Add(time.Minute).UTC().Format(time.RFC3339)

	if got := command(t, "dev-podman", "events", "--stream=false", "--format", "json",
		"--filter", "container="+identity.ID, "--filter", "event=start", "--since="+future); got != "" {
		t.Fatalf("explicit future event bound returned history: %s", got)
	}

	args := append([]string{"exec"}, provider...)
	args = append(args, "bash", "verify.sh", owner)

	if got := command(t, "devcontainer", args...); got != "sibling-command-ok" {
		t.Fatalf("sibling command returned %q", got)
	}

	t.Logf("SOCKET: host ID=%s canonical mount=%s fresh marker=%s command=sibling-command-ok; sentinel=%s preserved", identity.ID, workspace, owner, sentinel)
}
