package labtest

import (
	"encoding/json"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const observedID = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
const otherID = "abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789"

func nativeConsumerLab(t *testing.T) (*Lab, string, string, string, Container) {
	t.Helper()

	l := &Lab{T: t, Dir: t.TempDir()}
	project := l.Path("source project")
	profile := l.Path("synthetic profile")
	workspace := l.Path("tmp/devcorator-effective-controlled")

	l.Write("source project/source", []byte("original project\n"), 0600)
	l.Write("synthetic profile/source", []byte("original profile\n"), 0600)
	l.Write("state", []byte("before"), 0600)
	l.Write("before-select", nil, 0600)
	l.Write("after-select", []byte(observedID+"\n"), 0600)
	l.Write("native-output", []byte(`{"outcome":"success","containerId":"`+observedID+`","remoteUser":"nonroot","remoteWorkspaceFolder":"/workspace"}`+"\n"), 0600)

	container := Container{ID: observedID}
	container.Config.User = "nonroot"
	container.Config.Labels = map[string]string{
		"devcontainer.local_folder":   project,
		"devcontainer.config_file":    filepath.Join(project, ".devcontainer/devcontainer.json"),
		"devcorator.effective":        workspace,
		"devcorator.effective-config": filepath.Join(workspace, ".devcontainer", "devcontainer.json"),
	}

	container.Mounts = append(container.Mounts, struct{ Source, Destination string }{project, project})
	l.JSON("before-inspect", []Container{container})
	l.JSON("after-inspect", []Container{container})
	l.Write("tools/podman", []byte(`#!/bin/sh
set -eu
state=$(/bin/cat "$OBSERVATIONS/state")

case "$1" in
  ps)
    [ "$#" -eq 7 ] && [ "$2" = -aq ] && [ "$3" = --no-trunc ] || exit 81
    [ "$4" = --filter ] && [ "$5" = "label=devcontainer.local_folder=$PROJECT" ] || exit 82
    [ "$6" = --filter ] && [ "$7" = "label=devcontainer.config_file=$PROJECT/.devcontainer/devcontainer.json" ] || exit 83
    exec /bin/cat "$OBSERVATIONS/$state-select"
    ;;
  inspect)
    [ "$#" -eq 2 ] || exit 84
    selected=$(/bin/cat "$OBSERVATIONS/$state-select")
    [ "$2" = "$selected" ] || exit 85
    exec /bin/cat "$OBSERVATIONS/$state-inspect"
    ;;
  *) exit 86 ;;
esac
`), 0700)
	l.Write("tools/native", []byte(`#!/bin/sh
set -eu
[ "$#" -eq 7 ] && [ "$1" = up ] || exit 87
[ "$2" = --workspace-folder ] && [ "$3" = "$PROJECT" ] || exit 88
[ "$4" = --config ] && [ "$5" = "$PROJECT/.devcontainer/devcontainer.json" ] || exit 89
[ "$6" = --overlay ] && [ "$7" = "$PROFILE" ] || exit 90
printf after > "$OBSERVATIONS/state"
exec /bin/cat "$OBSERVATIONS/native-output"
`), 0700)
	l.Env = []string{"PATH=" + l.Path("tools"), "OBSERVATIONS=" + l.Dir, "PROJECT=" + project, "PROFILE=" + profile}

	// Go resolves program names before applying Cmd.Env, so isolate the parent lookup too.
	t.Setenv("PATH", l.Path("tools"))
	resolved, err := exec.LookPath("podman")

	Must(t, err)
	l.Equal(resolved, l.Path("tools/podman"))
	return l, l.Path("tools/native"), project, profile, container
}

func TestNativeUpConsumerObservesFreshAndReusedIdentity(t *testing.T) {
	l, binary, project, profile, container := nativeConsumerLab(t)
	before := l.Snapshot(project, profile)
	stdout := l.Read("native-output")
	fresh := l.Up(binary, "fresh", project, profile)

	l.Equal(fresh, NativeResult{ContainerID: observedID,
		EffectiveWorkspace: l.Path("tmp/devcorator-effective-controlled"),
		EffectiveConfig:    l.Path("tmp/devcorator-effective-controlled/.devcontainer/devcontainer.json")})
	l.Equal(l.Read("fresh.json"), stdout)
	l.Target("owned", fresh.ContainerID, project)
	l.Write("state", []byte("before"), 0600)
	l.Write("before-select", []byte(observedID+"\n"), 0600)
	l.JSON("before-inspect", []Container{container})

	reused := l.Up(binary, "reuse", project, profile)
	fresh.Reused = true

	l.Equal(reused, fresh)
	l.Equal(l.Read("reuse.json"), stdout)
	l.Equal(l.Snapshot(project, profile), before)
}

func TestNativeUpConsumerRejectsUnprovenIdentity(t *testing.T) {
	for _, name := range []string{
		"malformed stdout", "failed outcome", "missing native ID", "short native ID", "nonhex native ID",
		"native mismatch", "missing target", "ambiguous target", "short observed ID", "malformed inspection",
		"missing inspection", "multiple inspections", "inspect mismatch", "wrong project", "wrong source config",
		"missing effective workspace", "outside effective workspace", "unclean effective workspace",
		"missing effective config", "contradictory effective config", "wrong user", "missing source mount",
		"wrong mount destination", "ambiguous prior target", "missing prior metadata", "replacement", "changed effective identity",
	} {
		t.Run(name, func(t *testing.T) {
			l, binary, project, profile, container := nativeConsumerLab(t)
			before := l.Snapshot(project, profile)
			inspected := []Container{container}
			prior := false

			switch name {
			case "malformed stdout":
				l.Write("native-output", []byte("not JSON"), 0600)
			case "failed outcome":
				l.JSON("native-output", map[string]string{"outcome": "error", "containerId": observedID})
			case "missing native ID", "short native ID", "nonhex native ID", "native mismatch":
				id := map[string]string{"missing native ID": "", "short native ID": "0123", "nonhex native ID": strings.Repeat("z", 64), "native mismatch": otherID}[name]

				l.JSON("native-output", map[string]string{"outcome": "success", "containerId": id})
			case "missing target":
				l.Write("after-select", nil, 0600)
			case "ambiguous target":
				l.Write("after-select", []byte(observedID+"\n"+otherID+"\n"), 0600)
			case "short observed ID":
				l.Write("after-select", []byte("0123\n"), 0600)
			case "missing inspection":
				inspected = nil
			case "multiple inspections":
				inspected = append(inspected, container)
			case "inspect mismatch":
				inspected[0].ID = otherID
			case "wrong project":
				container.Config.Labels["devcontainer.local_folder"] = profile
			case "wrong source config":
				container.Config.Labels["devcontainer.config_file"] = filepath.Join(project, ".devcontainer/other.json")
			case "missing effective workspace":
				delete(container.Config.Labels, "devcorator.effective")
			case "outside effective workspace":
				container.Config.Labels["devcorator.effective"] = l.Path("tmp-other/effective")
			case "unclean effective workspace":
				container.Config.Labels["devcorator.effective"] = l.Path("tmp") + "/../escape"
			case "missing effective config":
				delete(container.Config.Labels, "devcorator.effective-config")
			case "contradictory effective config":
				container.Config.Labels["devcorator.effective-config"] = filepath.Join(project, ".devcontainer", "devcontainer.json")
			case "wrong user":
				inspected[0].Config.User = "root"
			case "missing source mount":
				inspected[0].Mounts = nil
			case "wrong mount destination":
				inspected[0].Mounts[0].Destination = "/other"
			case "ambiguous prior target":
				l.Write("before-select", []byte(observedID+"\n"+otherID+"\n"), 0600)
			case "missing prior metadata":
				prior = true

				l.JSON("before-inspect", []Container{{ID: observedID}})
			case "replacement":
				prior = true
				inspected[0].ID = otherID

				l.Write("after-select", []byte(otherID+"\n"), 0600)
				l.JSON("native-output", map[string]string{"outcome": "success", "containerId": otherID})
			case "changed effective identity":
				prior = true
				container.Config.Labels["devcorator.effective"] = l.Path("tmp/replacement")
				container.Config.Labels["devcorator.effective-config"] = l.Path("tmp/replacement/.devcontainer/devcontainer.json")
			}

			if prior {
				l.Write("before-select", []byte(observedID+"\n"), 0600)
			}

			l.JSON("after-inspect", inspected)

			if name == "malformed inspection" {
				l.Write("after-inspect", []byte("not JSON"), 0600)
			}

			result, err := l.observeUp(binary, "rejected", project, profile)

			if err == nil {
				data, _ := json.Marshal(result)

				t.Fatalf("unproven identity accepted: %s", data)
			}

			l.Equal(result, NativeResult{})
			l.Equal(l.Snapshot(project, profile), before)

			if name == "ambiguous prior target" || name == "missing prior metadata" {
				l.Equal(l.Read("state"), []byte("before"))
			}
		})
	}
}
