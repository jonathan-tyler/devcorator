package labtest

import (
	"errors"
	"os/exec"
	"slices"
	"strings"
)

const imageOwnerLabel = "devcorator.fixture-owner"

type FixtureResources struct {
	lab            *Lab
	containerLabel string
	journal        string
	containers     []string
}

// OwnFixture registers teardown before any engine mutation. The provider adds
// tag claims to the same journal before dispatching native CLI builds.
func (l *Lab) OwnFixture(containerLabel string) *FixtureResources {
	l.T.Helper()
	fixture := &FixtureResources{
		lab: l, containerLabel: containerLabel, journal: "image-claims-" + l.Owner,
	}

	l.Equal(l.Run("initial-containers-"+l.Owner, "podman", fixture.selector()...), "")
	l.Write(fixture.journal, nil, 0600)
	l.Setenv("APPLICATION_OWNED_TAGS", l.Path(fixture.journal))
	l.Setenv("APPLICATION_FIXTURE_OWNER", l.Owner)
	l.T.Cleanup(fixture.dispose)
	return fixture
}

func (f *FixtureResources) selector() []string {
	return []string{"ps", "-aq", "--no-trunc", "--filter", "label=" + f.containerLabel + "=" + f.lab.Owner}
}

func (f *FixtureResources) Build(tag string, args ...string) {
	f.lab.T.Helper()
	f.lab.RequireAbsent("image", tag)
	f.lab.Write(f.journal, append(f.lab.Read(f.journal), (tag+"\n")...), 0600)
	options := []string{"build", "--pull=never", "--network=none", "--jobs=1", "--memory=512m",
		"--label", imageOwnerLabel + "=" + f.lab.Owner, "--tag", tag}

	f.lab.Run("build-"+strings.ReplaceAll(tag, "/", "-"), "podman", append(options, args...)...)
}

func (l *Lab) RequireAbsent(kind, name string) {
	l.T.Helper()
	_, _, err := l.Command(Context(), "claim-"+strings.ReplaceAll(name, "/", "-"), "podman", kind, "exists", name)
	var exit *exec.ExitError

	if !errors.As(err, &exit) || exit.ExitCode() != 1 {
		l.T.Fatalf("cannot claim fresh %s %s: %v", kind, name, err)
	}
}

func (f *FixtureResources) TrackContainer(id string) {
	f.lab.T.Helper()
	f.lab.Equal(len(id), 64)

	if !slices.Contains(f.containers, id) {
		f.containers = append(f.containers, id)
	}
}

func (f *FixtureResources) RemoveContainer(id string) bool {
	l := f.lab
	l.T.Helper()
	selector := []string{"ps", "-aq", "--no-trunc", "--filter", "id=" + id}
	found, err := l.cleanupCommand("podman", selector...)

	if err != nil {
		l.T.Errorf("inspect container %s existence: %v", id, err)
		return false
	}

	if found == "" {
		return true
	}

	format := `{{.ID}} {{index .Config.Labels "` + f.containerLabel + `"}}`
	binding, err := l.cleanupCommand("podman", "container", "inspect", "--format", format, id)

	if err != nil || found != id || binding != id+" "+l.Owner {
		l.T.Errorf("refusing removal of container %s: unexpected owner or identity (%q, %v)", id, binding, err)
		return false
	}

	_, removeErr := l.cleanupCommand("podman", "rm", "-f", id)
	remaining, err := l.cleanupCommand("podman", selector...)

	if removeErr != nil || err != nil || remaining != "" {
		l.T.Errorf("teardown of container %s: removal=%v verification=%v remaining=%q", id, removeErr, err, remaining)
		return false
	}

	l.T.Logf("removed owned container %s", id)
	return true
}

func (f *FixtureResources) dispose() {
	l := f.lab
	discovered, discoveryErr := l.cleanupCommand("podman", f.selector()...)

	if discoveryErr != nil {
		l.T.Errorf("discover containers under %s: %v", l.Owner, discoveryErr)
	}

	for _, id := range strings.Fields(discovered) {
		f.TrackContainer(id)
	}

	containers := map[string]bool{}

	for _, id := range f.containers {
		containers[id] = f.RemoveContainer(id)
	}

	tagResults := map[string]map[string]any{}
	tags := strings.Fields(string(l.Read(f.journal)))

	for _, tag := range slices.Backward(tags) {
		if _, seen := tagResults[tag]; !seen {
			tagResults[tag] = f.removeTag(tag)
		}
	}

	l.JSON("teardown-"+l.Owner+".json", map[string]any{
		"owner": l.Owner, "containersAbsent": containers, "tags": tagResults,
	})
}

func (f *FixtureResources) removeTag(tag string) map[string]any {
	l := f.lab
	result := map[string]any{"absent": false}
	_, err := l.cleanupCommand("podman", "image", "exists", tag)
	var exit *exec.ExitError

	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		result["absent"] = true
		return result
	}

	if err != nil {
		l.T.Errorf("inspect tag %s existence: %v", tag, err)
		return result
	}

	format := `{{.Id}} {{index .Labels "` + imageOwnerLabel + `"}} {{range .RepoTags}}{{.}} {{end}}`
	binding, err := l.cleanupCommand("podman", "image", "inspect", "--format", format, tag)
	fields := strings.Fields(binding)

	if err != nil || len(fields) < 3 || fields[1] != l.Owner || !slices.Contains(fields[2:], tag) {
		l.T.Errorf("refusing to untag %s: unexpected owner or tag binding (%q, %v)", tag, binding, err)
		return result
	}

	id := fields[0]
	result["imageID"] = id
	_, removeErr := l.cleanupCommand("podman", "image", "untag", id, tag)
	_, err = l.cleanupCommand("podman", "image", "exists", tag)

	if removeErr != nil || !errors.As(err, &exit) || exit.ExitCode() != 1 {
		l.T.Errorf("teardown of image %s tag %s: removal=%v verification=%v", id, tag, removeErr, err)
		return result
	}

	result["absent"] = true
	l.T.Logf("removed owned tag %s from %s", tag, id)
	return result
}
