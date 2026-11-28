package workspacelifecycle_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/jonathan-tyler/devcorator/tests/internal/labtest"
)

const childSource = "synthetic child repository bytes\n"

type overlappingSubject struct {
	id, workspace, mountedSource string
}

func overlapping(s *scene) {
	parent := s.Path("parent")
	child := filepath.Join(parent, "child")
	nested := filepath.Join(child, "src")
	config := filepath.Join(child, ".devcontainer/devcontainer.json")
	missingWorkspace := s.Path("unknown-config")

	labtest.Must(s.T, os.MkdirAll(nested, 0755))
	labtest.Must(s.T, os.Mkdir(missingWorkspace, 0700))
	s.Run(s.name("child-git-init"), "git", "init", "--quiet", "--template=", child)
	s.Write("parent/child/src/source.txt", []byte(childSource), 0644)
	s.JSON("parent/child/.devcontainer/devcontainer.json", map[string]any{
		"image": s.image, "workspaceFolder": "/workspace",
		"workspaceMount": "source=${localWorkspaceFolder},target=/workspace,type=bind,readonly",
		"mounts":         []string{"source=" + s.volume + ",target=/data,type=volume"},
		"containerUser":  "nonroot", "remoteUser": "nonroot", "updateRemoteUserUID": false,
		"runArgs": []string{"--name=${localEnv:LIFECYCLE_SUBJECT}", "--network=" + s.network,
			"--memory=128m", "--cpus=0.25", "--pids-limit=64", "--security-opt=label=disable",
			"--label=devcorator.lifecycle-proof=" + s.Owner},
	})
	s.JSON("parent/child/.devcontainer/devcontainer-lock.json", map[string]any{"features": map[string]any{}})

	protected := []string{parent, s.Path("settings")}
	before := s.Snapshot(protected...)

	s.JSON("overlap-source.before.json", before)
	s.T.Cleanup(func() {
		after := s.Snapshot(protected...)

		s.JSON("overlap-source.after.json", after)
		s.Equal(after, before)
	})

	start := func(label, workspace, mountedSource string) overlappingSubject {
		id := s.start(label, "devcontainer", workspace, config,
			"--id-label", "devcontainer.local_folder="+workspace,
			"--id-label", "devcontainer.config_file="+config)

		subject := overlappingSubject{id: id, workspace: workspace, mountedSource: mountedSource}
		record := s.inspect(id)

		s.Equal(record.Config.Labels["devcontainer.local_folder"], workspace)
		s.Equal(record.Config.Labels["devcontainer.config_file"], config)
		s.Equal(len(record.Mounts), 2)

		mounts := map[string]string{}

		for _, mount := range record.Mounts {
			switch mount.Destination {
			case "/workspace":
				s.Equal(mount.Type, "bind")
				s.Equal(mount.RW, false)
				mounts[mount.Destination] = mount.Source
			case "/data":
				s.Equal(mount.Type, "volume")
				s.Equal(mount.RW, true)
				mounts[mount.Destination] = mount.Name
			default:
				s.T.Fatalf("unexpected mount on %s: %+v", id, mount)
			}
		}

		s.Equal(mounts, map[string]string{"/workspace": workspace, "/data": s.volume})
		s.Equal(s.engine(label+"-mounted-source", "exec", id, "cat", mountedSource), childSource)
		data := "overlapping workspace data " + id

		// Seed via the sentinel, which owns the volume's writable user mapping.
		s.engine(label+"-seed-data", "exec", s.running, "sh", "-c", "printf '%s' \"$2\" > /data/\"$1\"", "sh", id, data)
		s.Equal(s.engine(label+"-read-data", "exec", id, "cat", "/data/"+id), data)
		s.volumeData[id] = data
		return subject
	}

	parentTarget := start("overlapping-parent", parent, "/workspace/child/src/source.txt")
	childTarget := start("overlapping-child", child, "/workspace/src/source.txt")
	unknown := s.raw("unknown-config", missingWorkspace, "", nil)
	unchanged := map[string]inspected{
		parentTarget.id: s.inspect(parentTarget.id),
		childTarget.id:  s.inspect(childTarget.id),
		unknown:         s.inspect(unknown),
	}

	preserved := func(label, parentState, childState string) {
		s.T.Helper()
		s.Equal(s.states(), map[string]string{
			parentTarget.id: parentState, childTarget.id: childState, unknown: "running",
			s.running: "running", s.stopped: "exited",
		})
		s.Equal(s.inspect(unknown), unchanged[unknown])
		s.Equal(s.engine(label+"-unknown-marker", "exec", unknown, "cat", "/tmp/exact-id"), unknown)

		for _, subject := range []overlappingSubject{parentTarget, childTarget} {
			if record, ok := unchanged[subject.id]; ok {
				s.Equal(s.inspect(subject.id), record)

				if record.State.Running {
					s.Equal(s.engine(label+"-marker", "exec", subject.id, "cat", "/tmp/exact-id"), subject.id)
					s.Equal(s.engine(label+"-source", "exec", subject.id, "cat", subject.mountedSource), childSource)
					s.Equal(s.engine(label+"-target-data", "exec", subject.id, "cat", "/data/"+subject.id), s.volumeData[subject.id])
				} else {
					snapshot := s.name(label + "-stopped-marker")
					s.engine(label+"-copy-marker", "cp", subject.id+":/tmp/exact-id", s.Path(snapshot))
					s.Equal(string(s.Read(snapshot)), subject.id)
				}
			}
		}

		s.preserved(label)
		s.Equal(s.Snapshot(protected...), before)
	}

	preserved("overlap-baseline", "running", "running")
	s.overlapList("default-parent", parent, parentTarget.id)
	s.overlapList("default-child", child, childTarget.id)
	s.overlapList("default-nested", nested, "")
	s.overlapList("explicit-parent", nested, parentTarget.id, "--workspace-folder", "../..")
	s.overlapList("explicit-child", nested, childTarget.id, "--workspace-folder", "..")
	s.overlapList("unknown-config", missingWorkspace, unknown)

	for _, subject := range []overlappingSubject{parentTarget, childTarget} {
		label := "consistent-" + filepath.Base(subject.workspace)
		out, diagnostic, err := s.command(label, nested, "exec", "--workspace-folder", subject.workspace,
			"--config", config, "--container-id", subject.id, "--", "sh", "-c",
			"cat /tmp/exact-id; printf '\\n'; printf '<%s>\\n' \"$@\"; printf 'child stderr' >&2; exit 27",
			"sh", "--config", "literal value", "", "--pick")
		exit, ok := err.(*exec.ExitError)

		if !ok || exit.ExitCode() != 27 {
			s.T.Fatalf("%s: wanted child exit 27, got %v; stdout=%q stderr=%q", label, err, out, diagnostic)
		}

		s.Equal(out, subject.id+"\n<--config>\n<literal value>\n<>\n<--pick>\n")
		s.Equal(diagnostic, "child stderr")
	}

	s.Equal(s.ok("unknown-explicit-id", nested, "exec", "--container-id", unknown, "cat", "/tmp/exact-id"), unknown)
	s.Contains(s.reject("ambiguous-config", nested, "exec", "--config", config, "printf", "must not execute"), "multiple eligible containers")
	s.Contains(s.reject("nested-no-fallback", nested, "exec", "printf", "must not execute"), "no eligible exec target")
	s.Contains(s.reject("unknown-not-automatic", missingWorkspace, "exec", "printf", "must not execute"), "no eligible exec target")
	s.Contains(s.reject("unknown-config-mismatch", nested, "exec", "--container-id", unknown, "--config", config, "printf", "must not execute"),
		"no eligible exec target")
	s.Contains(s.reject("contradictory-workspace", child, "down", "--workspace-folder", parent, "--config", config, "--container-id", childTarget.id),
		"no eligible down target")
	s.Contains(s.reject("contradictory-config", parent, "stop", "--workspace-folder", parent, "--config", "different.json", "--container-id", parentTarget.id),
		"no eligible stop target")
	preserved("overlap-after-refusals", "running", "running")

	s.Equal(s.ok("stop-child", child, "stop"), "stop: "+childTarget.id+"\n")
	stoppedChild := s.inspect(childTarget.id)
	s.Equal(stoppedChild.Config.Labels, unchanged[childTarget.id].Config.Labels)
	s.Equal(stoppedChild.Mounts, unchanged[childTarget.id].Mounts)
	unchanged[childTarget.id] = stoppedChild
	preserved("child-stopped", "running", "exited")
	s.overlapList("child-running-only", child, "")
	s.overlapList("child-all", child, childTarget.id, "--all")
	s.overlapList("parent-still-running", parent, parentTarget.id, "--all")

	s.Equal(s.ok("stop-child-noop", parent, "stop", "--container-id", childTarget.id), childTarget.id+" is already stopped; unchanged\n")
	preserved("child-noop", "running", "exited")
	s.Equal(s.ok("down-running-parent", child, "down", "--workspace-folder", parent, "--config", config),
		"down: "+parentTarget.id+"\n")
	delete(unchanged, parentTarget.id)
	preserved("parent-removed", "absent", "exited")
	s.overlapList("parent-empty", parent, "", "--all")

	s.Equal(s.ok("down-stopped-child", parent, "down", "--container-id", childTarget.id), "down: "+childTarget.id+"\n")
	delete(unchanged, childTarget.id)
	preserved("child-removed", "absent", "absent")
	s.overlapList("child-empty", child, "", "--all")
}

func (s *scene) overlapList(label, cwd, id string, selectors ...string) {
	s.T.Helper()
	s.T.Logf("list %s: caller=%q selectors=%q", label, cwd, selectors)

	want := []target{}
	table := []string{"ID NAME STATE WORKSPACE CONFIG"}

	if id != "" {
		record := s.inspect(id)
		row := target{
			ID: id, Name: strings.TrimPrefix(record.Name, "/"), State: record.State.Status,
			WorkspaceFolder: record.Config.Labels["devcontainer.local_folder"],
		}

		config := "unknown"

		if original, ok := record.Config.Labels["devcontainer.config_file"]; ok {
			config = original
			row.ConfigFile = &original
		}

		want = append(want, row)
		table = append(table, strings.Join([]string{row.ID, row.Name, row.State, row.WorkspaceFolder, config}, " "))
	}

	args := append([]string{"list"}, selectors...)
	out := s.ok(label+"-json", cwd, append(args, "--json")...)

	s.Equal(labtest.Decode[[]target](s.T, []byte(out)), want)
	lines := strings.Split(strings.TrimSuffix(s.ok(label+"-table", cwd, args...), "\n"), "\n")

	s.Equal(len(lines), len(table))

	for i, line := range lines {
		s.Equal(strings.Fields(line), strings.Fields(table[i]))
	}
}
