package profileruntime_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jonathan-tyler/devcorator/tests/internal/labtest"
)

type applicationProof struct {
	*labtest.Lab
	binary, profile, image, engine, fixture string
	resources                               *labtest.FixtureResources
}

const applicationOwnerLabel = "devcorator.application-proof"

type definition struct {
	name, config, project, workspace, origin string
	external                                 bool
}

// TestProfileApplicationRuntime observes installation independently of configuration inspection.
func TestProfileApplicationRuntime(t *testing.T) {
	l := labtest.Open(t, os.Getenv("OVERLAY_PROFILE_PROOF_DIR")+"-application", os.Getenv("TEST_RUN_PREFIX")+"-application")

	labtest.Must(t, os.Mkdir(l.Dir, 0700))
	l.ProtectRepository()

	for _, name := range []string{"tmp", "settings", "docker", "caller"} {
		labtest.Must(t, os.Mkdir(l.Path(name), 0700))
	}

	l.Setenv("TMPDIR", l.Path("tmp"))
	l.Setenv("XDG_CONFIG_HOME", l.Path("settings"))
	l.Setenv("DOCKER_CONFIG", l.Path("docker"))
	l.Setenv("REGISTRY_AUTH_FILE", l.Path("registry-auth.json"))
	l.Write("registry-auth.json", []byte("{}\n"), 0600)
	l.Equal(strings.TrimSpace(l.Run("cli-version", "devcontainer", "--version")), "0.91.0")
	l.Run("engine-version", "podman", "version")
	l.Run("engine-info", "podman", "info")

	p := &applicationProof{
		Lab: l, binary: l.Binary(os.Getenv("OVERLAY_PROFILE_BINARY")),
		profile: l.Path("overlay-profiles/selected"), image: "localhost/" + l.Owner + "-project:latest",
		engine: l.Path("target-podman"), fixture: filepath.Join(l.Repo, "tests/profile-runtime/fixture"),
	}

	base := "localhost/" + l.Owner + "-base:latest"
	fixture := l.OwnFixture(applicationOwnerLabel)
	fixture.Build(base, p.fixture)
	fixture.Build(p.image, "--build-arg", "BASE="+base, "--build-arg", "IDENTITY=project-image", filepath.Join(p.fixture, "application"))

	sentinel := strings.TrimSpace(l.Run("sentinel-create", "podman", "run", "-d", "--pull=never", "--name", l.Owner+"-sentinel",
		"--label", applicationOwnerLabel+"="+l.Owner, "--memory=128m", "--pids-limit=64", base, "sleep", "infinity"))

	fixture.TrackContainer(sentinel)
	l.Run("sentinel-write", "podman", "exec", sentinel, "sh", "-c", "printf 'preserved sentinel\\n' > /tmp/sentinel")
	imageID := l.Run("sentinel-tag-before", "podman", "image", "inspect", "--format", "{{.Id}}", base)

	preserved := func(name string) {
		l.Equal(l.Run(name+"-sentinel-bytes", "podman", "exec", sentinel, "cat", "/tmp/sentinel"), "preserved sentinel\n")
		l.Equal(l.Run(name+"-sentinel-state", "podman", "container", "inspect", "--format", "{{.ID}} {{.State.Status}}", sentinel), sentinel+" running\n")
		l.Equal(l.Run(name+"-sentinel-tag", "podman", "image", "inspect", "--format", "{{.Id}}", base), imageID)
	}

	l.Copy(filepath.Join(p.fixture, "application/profile"), p.profile)
	l.Copy(filepath.Join(p.fixture, "application/target-podman.sh"), p.engine)
	labtest.Must(t, os.Chmod(p.engine, 0700))

	for _, scenario := range []struct {
		name            string
		build, external bool
	}{
		{"image", false, false}, {"build", true, false},
		{"external-image", false, true}, {"external-build", true, true},
	} {
		definitions := *p
		definitions.Lab = p.With(t)
		definitions.Owner += "-" + scenario.name
		d := definitions.definition(scenario.name, scenario.build, scenario.external)

		passed := t.Run(scenario.name, func(t *testing.T) {
			child := p.scoped(t, scenario.name)

			child.protect(scenario.name+"-inputs", filepath.Dir(d.config), child.profile)
			child.Repo = l.Path("caller")

			if scenario.name == "external-image" {
				child.Repo = d.project
			}

			child.exercise(d)
		})
		preserved(scenario.name)

		if !passed {
			t.FailNow()
		}
	}

	t.Run("overlay-profile-selection", func(t *testing.T) { p.scoped(t, "selection").selection(t) })
	t.Run("Collection", p.collection)
	t.Run("NativeLookup", p.nativeLookup)

	for _, test := range []struct {
		name string
		run  func(*applicationProof, *testing.T)
	}{
		{"CallerPaths", (*applicationProof).callerPaths},
		{"MixedPaths", (*applicationProof).mixedPaths},
		{"FailedLaunch", (*applicationProof).failedLaunch},
	} {
		passed := t.Run(test.name, func(t *testing.T) { test.run(p.scoped(t, strings.ToLower(test.name)), t) })
		preserved(test.name)

		if !passed {
			t.FailNow()
		}
	}
}

func (p *applicationProof) scoped(t *testing.T, name string) *applicationProof {
	child := *p
	child.Lab = p.With(t)
	child.Owner += "-" + name
	temp := child.Path("tmp-" + name)

	labtest.Must(t, os.Mkdir(temp, 0700))
	child.Setenv("TMPDIR", temp)
	child.resources = child.OwnFixture(applicationOwnerLabel)
	return &child
}

func (p *applicationProof) readImage(name, image, file string) string {
	p.T.Helper()
	id := strings.TrimSpace(p.Run(name+"-create", "podman", "create", "--pull=never", "--name", p.Owner+"-"+name,
		"--label", applicationOwnerLabel+"="+p.Owner, "--memory=128m", "--pids-limit=64",
		"--security-opt=no-new-privileges", "--entrypoint", "cat", image, file))

	p.resources.TrackContainer(id)
	return p.Run(name+"-read", "podman", "start", "--attach", id)
}

func (p *applicationProof) failedLaunch(t *testing.T) {
	project := p.Path("failed-launch")
	config := filepath.Join(project, ".devcontainer/devcontainer.json")
	d := p.pathDefinition("failed-launch", project, config)
	data := labtest.Lab{T: t, Dir: filepath.Dir(config)}
	definition := labtest.Decode[map[string]any](t, data.Read("devcontainer.json"))

	definition["postCreateCommand"] = []string{"sh", "-c", "printf 'fixture controlled failure\\n' >&2; exit 37"}
	definition["waitFor"] = "postCreateCommand"
	data.JSON("devcontainer.json", definition)
	p.Setenv("APPLICATION_SUBJECT_NAME", p.Owner)
	args := append([]string{"up", "--buildkit=never", "--no-lockfile"}, p.pathArgs(d)...)
	out, diagnostics, err := p.Command(labtest.Context(), "controlled-failure", "devcontainer", args...)

	if exit, ok := err.(*exec.ExitError); !ok || exit.ExitCode() != 1 {
		t.Fatalf("expected native launch to fail in the fixture lifecycle hook, got %v", err)
	}

	result := labtest.Decode[struct{ Outcome, Description, ContainerID string }](t, []byte(out))

	p.Equal(result.Outcome, "error")
	p.Equal(result.Description, "postCreateCommand from devcontainer.json failed.")
	p.Contains(diagnostics, "failed with exit code 37")
	id := strings.TrimSpace(p.Run("failed-launch-owned-container", "podman", "ps", "-aq", "--no-trunc",
		"--filter", fmt.Sprintf("label=%s=%s", applicationOwnerLabel, p.Owner)))

	p.Equal(id, result.ContainerID)
	p.resources.TrackContainer(id)
	p.T.Logf("native lifecycle hook failed after creating owned container %s", id)
}

func (p *applicationProof) definition(name string, build, external bool) definition {
	project := p.Path("caller/" + name)
	configDir := filepath.Join(project, ".devcontainer")

	if external {
		configDir = p.Path("definitions/" + name)
	}

	d := definition{name: name, project: project, config: filepath.Join(configDir, "devcontainer.json"), workspace: "/project/" + name, origin: "project-image", external: external}
	config := map[string]any{
		"name": "Same project name", "image": p.image,
		"containerUser": "nonroot", "remoteUser": "nonroot", "updateRemoteUserUID": false,
		"workspaceFolder":   d.workspace,
		"workspaceMount":    "source=${localWorkspaceFolder},target=" + d.workspace + ",type=bind",
		"runArgs":           []string{"--label=devcorator.application-proof=" + p.Owner},
		"mounts":            []string{"source=" + configDir + "/resource,target=/definition-resource,type=bind,readonly"},
		"initializeCommand": []string{"sh", "-c", "test \"$(cat '" + configDir + "/resource')\" = 'original definition resource' && printf 'initialize|%s\\n' \"$PWD\" > initialize-event"},
		"postCreateCommand": []string{"sh", "-c", "test \"$(cat /definition-resource)\" = 'original definition resource' && printf '%s|%s|%s\\n' \"$(id -un)\" \"$HOME\" \"$PWD\" > create-event"},
		"waitFor":           "postCreateCommand", "features": map[string]any{"./extra": map[string]string{"message": "project-wins"}},
	}

	data := labtest.Lab{T: p.T, Dir: configDir}
	data.Write("resource", []byte("original definition resource\n"), 0600)
	data.Copy(filepath.Join(p.fixture, "application/extra"), filepath.Join(configDir, "extra"))
	data.JSON("devcontainer-lock.json", map[string]any{"features": map[string]any{}})

	if build {
		delete(config, "image")
		config["build"] = map[string]any{"context": "context", "dockerfile": "Containerfile", "args": map[string]string{"BASE": p.image}, "options": []string{"--memory=512m", "--jobs=1"}}
		data.Copy(filepath.Join(p.fixture, "application/ProjectContainerfile"), filepath.Join(configDir, "Containerfile"))
		data.Write("context/build-resource", []byte("original relative build resource\n"), 0600)
		d.origin = "final-project-stage"
	}

	data.JSON("devcontainer.json", config)
	labtest.Must(p.T, os.MkdirAll(project, 0700))
	p.Copy(filepath.Join(p.fixture, "application/assert.sh"), filepath.Join(project, "assert.sh"))
	p.JSON(name+"-paths.json", d.paths(p.profile, p.Repo))
	return d
}

func (d definition) paths(profile, caller string) map[string]string {
	return map[string]string{"config": d.config, "profile": profile, "caller": caller, "project": d.project, "workspace": d.workspace}
}

func (p *applicationProof) protect(name string, paths ...string) {
	before := p.Snapshot(paths...)

	p.JSON(name+"-before.json", before)
	p.T.Cleanup(func() {
		after := p.Snapshot(paths...)

		p.JSON(name+"-after.json", after)
		p.Equal(after, before)
	})
}

func (p *applicationProof) exercise(d definition) {
	workspace := d.project

	if p.Repo == d.project {
		workspace = "."
	}

	if d.external {
		settingsHome := p.Path(d.name + "-settings")
		settings := labtest.Lab{T: p.T, Dir: filepath.Join(settingsHome, "devcorator")}
		collection := settings.Path("overlay-profiles")
		config := map[string]string{}
		example := p.profile

		if d.name == "external-image" {
			relativeCollection := "../../configured overlay profiles"
			collection = filepath.Join(settings.Dir, relativeCollection)
			config["overlayProfilesDirectory"] = relativeCollection
		}

		settings.JSON("config.jsonc", config)
		p.Setenv("XDG_CONFIG_HOME", settingsHome)
		p.profile = filepath.Join(collection, "selected")
		p.Copy(example, p.profile)
		p.protect(d.name+"-selection-inputs", settingsHome, collection)
	}

	p.Setenv("APPLICATION_SUBJECT_NAME", p.Owner+"-"+d.name)
	p.JSON(d.name+"-paths.json", d.paths(p.profile, p.Repo))
	args := []string{"--docker-path", p.engine, "--docker-compose-path", "/usr/bin/false", "--config", d.config, "--workspace-folder", workspace,
		"--additional-features", `{"./extra":{"message":"additional-loses"}}`, "--additional-features", `{"./extra":{"message":"additional-loses"}}`}
	explicit := append(append([]string{}, args...), "--overlay", p.profile)

	configuration := labtest.Decode[struct{ Configuration map[string]any }](p.T,
		[]byte(p.Run(d.name+"-configuration", p.binary, append([]string{"read-configuration"}, explicit...)...)))

	p.Equal(configuration.Configuration["workspaceFolder"], d.workspace)
	built := labtest.Decode[struct{ ImageName []string }](p.T, []byte(p.Run(d.name+"-build", p.binary, append([]string{"build"}, explicit...)...)))

	p.Equal(len(built.ImageName) > 0, true)
	p.Run(d.name+"-build-image-inspect", "podman", "image", "inspect", built.ImageName[0])

	if d.origin == "final-project-stage" {
		p.Equal(p.readImage(d.name+"-build-image-resource", built.ImageName[0], "/usr/local/share/project-build-resource"), "original relative build resource\n")
	}

	up := append([]string{"up"}, args...)
	up = append(up, "--buildkit=never")
	explicitUp := append(append([]string{}, up...), "--overlay", p.profile)
	var output []byte

	if d.external {
		var transcript string

		output, transcript = p.terminal(d.name+"-up", append(up, "--pick"), nil, nil, true)
		p.Contains(transcript, "Selected overlay profile")
		p.Contains(transcript, p.profile)
		p.Equal(strings.Contains(transcript, "Select project configuration"), false)
	} else {
		output = []byte(p.Run(d.name+"-up", p.binary, explicitUp...))
	}

	result := labtest.Decode[struct{ Outcome, ContainerID string }](p.T, output)

	p.Equal(result.Outcome, "success")
	p.observe(d, result.ContainerID)

	// Reuse is not fresh installation; only the first up establishes installed content.
	reused := labtest.Decode[struct{ ContainerID string }](p.T, []byte(p.Run(d.name+"-reuse", p.binary, explicitUp...)))

	p.Equal(reused.ContainerID, result.ContainerID)
	p.T.Logf("%s fresh target=%s; second up reused same ID", d.name, result.ContainerID)
}

func (p *applicationProof) observe(d definition, id string) {
	p.resources.TrackContainer(id)
	containers := labtest.Decode[[]labtest.Container](p.T, []byte(p.Run(d.name+"-independent-inspect", "podman", "inspect", id)))

	p.Equal(len(containers), 1)
	p.Equal(containers[0].ID, id)
	p.Equal(containers[0].Config.User, "nonroot")
	p.Equal(containers[0].Config.Labels["devcontainer.local_folder"], d.project)
	p.Equal(containers[0].Config.Labels["devcontainer.config_file"], d.config)

	limits := labtest.Decode[[]struct {
		Name       string
		HostConfig struct {
			Memory, CpuQuota, PidsLimit int64
			SecurityOpt                 []string
		}
	}](p.T, p.Read(d.name+"-independent-inspect.json"))

	p.Equal(limits[0].Name, p.Owner+"-"+d.name)
	p.Equal(limits[0].HostConfig.Memory, int64(512*1024*1024))
	p.Equal(limits[0].HostConfig.CpuQuota, int64(100000))
	p.Equal(limits[0].HostConfig.PidsLimit, int64(128))
	p.Contains(strings.Join(limits[0].HostConfig.SecurityOpt, " "), "no-new-privileges")
	mounted := false

	for _, mount := range containers[0].Mounts {
		mounted = mounted || mount.Source == d.project && mount.Destination == d.workspace
		p.Equal(strings.Contains(mount.Destination, "podman.sock"), false)
		p.Equal(strings.Contains(mount.Destination, "docker.sock"), false)
	}

	p.Equal(mounted, true)
	p.Run(d.name+"-actual-image", "podman", "image", "inspect", containers[0].Image)
	installed := p.Run(d.name+"-installed", "podman", "exec", "--workdir", d.workspace, id, "sh", "assert.sh", d.origin)

	p.Contains(installed, "nonroot|/home/nonroot|"+d.workspace+"|"+d.origin)
	data := labtest.Lab{T: p.T, Dir: d.project}

	p.Equal(string(data.Read("initialize-event")), "initialize|"+d.project+"\n")
	p.Equal(string(data.Read("create-event")), "nonroot|/home/nonroot|"+d.workspace+"\n")

	if d.origin == "final-project-stage" {
		p.Equal(p.Run(d.name+"-final-build-resource", "podman", "exec", id, "cat", "/usr/local/share/project-build-resource"), "original relative build resource\n")
	}
}

func (p *applicationProof) collection(t *testing.T) {
	for _, scenario := range []string{"default", "relative", "absolute", "home", "explicit", "zero", "multiple"} {
		t.Run(scenario, func(t *testing.T) {
			child := *p
			child.Lab = p.With(t)
			base := "collections/" + scenario
			settings := child.Path(base + "/settings/devcorator")
			collection := filepath.Join(settings, "overlay-profiles")
			configuration := map[string]any{}

			child.Setenv("XDG_CONFIG_HOME", child.Path(base+"/settings"))

			switch scenario {
			case "relative":
				configuration["overlayProfilesDirectory"] = "../../alternate profiles"
				collection = child.Path(base + "/alternate profiles")
			case "absolute":
				collection = child.Path(base + "/absolute profiles")
				configuration["overlayProfilesDirectory"] = collection
			case "home":
				child.Setenv("XDG_CONFIG_HOME", "")
				child.Setenv("HOME", child.Path(base+"/home"))
				settings = child.Path(base + "/home/.config/devcorator")
				collection = filepath.Join(settings, "overlay-profiles")
			}

			data := labtest.Lab{T: t, Dir: settings}

			data.JSON("config.jsonc", configuration)
			labtest.Must(t, os.MkdirAll(collection, 0700))

			if scenario != "zero" {
				child.Copy(p.profile, filepath.Join(collection, "one"))
			}

			if scenario == "multiple" {
				child.Copy(p.profile, filepath.Join(collection, "two"))
			}

			child.protect("collection-"+scenario, settings, collection)
			args := []string{"read-configuration", "--pick", "--config", p.Path("caller/image/.devcontainer/devcontainer.json")}

			if scenario == "explicit" {
				relative, err := filepath.Rel(child.Repo, p.profile)

				labtest.Must(t, err)
				args = append(args, "--overlay", relative)
			}

			success := scenario != "zero"
			prompts, keys := []string{}, []string{}

			if scenario == "multiple" {
				prompts, keys = []string{"Select overlay profile"}, []string{"\x1b[B\r"}
			}

			out, text := child.terminal("collection-"+scenario, args, prompts, keys, success)

			if success {
				result := labtest.Decode[struct{ Configuration map[string]any }](t, out)

				child.Equal(result.Configuration["image"], p.image)
				child.Equal(result.Configuration["workspaceFolder"], "/project/image")

				if scenario == "explicit" {
					child.Equal(strings.Contains(text, "Select overlay profile"), false)
				} else {
					child.Contains(text, "Selected overlay profile")
				}
			} else {
				child.Contains(text, "no eligible overlay profiles")
			}
		})
	}
}

func (p *applicationProof) nativeLookup(t *testing.T) {
	for _, layout := range []string{"mixed", "flat", "missing", "malformed"} {
		t.Run(layout, func(t *testing.T) {
			child := *p
			child.Lab = p.With(t)
			child.Repo = p.Path("native-lookup/" + layout)
			data := labtest.Lab{T: t, Dir: child.Repo}

			data.JSON(".devcontainer/named/devcontainer.json", map[string]any{"name": "recursive alternative", "image": p.image})
			data.JSON("nested/.devcontainer.json", map[string]any{"image": p.image})

			if layout == "mixed" || layout == "flat" {
				data.JSON(".devcontainer.json", map[string]any{"name": "flat", "image": p.image})
			}

			if layout == "mixed" {
				data.JSON(".devcontainer/devcontainer.json", map[string]any{"name": "conventional", "image": p.image})
			}

			if layout == "malformed" {
				data.Write(".devcontainer/devcontainer.json", []byte("not a configuration"), 0600)
			}

			// An unusable collection must have no effect without --pick, including explicit profiles.
			child.JSON("native-settings/"+layout+"/devcorator/config.jsonc", map[string]any{"overlayProfilesDirectory": "not-a-directory"})
			child.Write("native-settings/"+layout+"/devcorator/not-a-directory", []byte("not scanned"), 0600)
			child.Setenv("XDG_CONFIG_HOME", p.Path("native-settings/"+layout))
			child.protect("native-lookup-"+layout, child.Repo, p.Path("native-settings/"+layout))
			success := layout == "mixed" || layout == "flat"

			for _, profile := range []bool{false, true} {
				name := layout + "-plain"
				args := []string{"read-configuration", "--workspace-folder", child.Repo, "--docker-path", "podman", "--docker-compose-path", "/usr/bin/false"}

				if profile {
					name = layout + "-profile"
					args = append(args, "--overlay", p.profile)
				}

				nativeOut, nativeLog, nativeErr := child.Command(labtest.Context(), name+"-direct", "devcontainer", "read-configuration", "--workspace-folder", child.Repo, "--docker-path", "podman", "--docker-compose-path", "/usr/bin/false")
				wrappedOut, wrappedLog, wrappedErr := child.Command(labtest.Context(), name+"-wrapped", p.binary, args...)

				child.Equal(nativeErr == nil, success)
				child.Equal(wrappedErr == nil, success)
				child.Equal(strings.Contains(wrappedLog, "Select "), false)
				out, text := child.terminal(name+"-terminal", args, nil, nil, success)

				child.Equal(strings.Contains(text, "Select "), false)

				if success {
					native := labtest.Decode[struct{ Configuration map[string]any }](t, []byte(nativeOut))
					wrapped := labtest.Decode[struct{ Configuration map[string]any }](t, []byte(wrappedOut))
					terminal := labtest.Decode[struct{ Configuration map[string]any }](t, out)
					want := "flat"

					if layout == "mixed" {
						want = "conventional"
					}

					child.Equal(native.Configuration["name"], want)
					child.Equal(wrapped.Configuration["name"], want)
					child.Equal(terminal.Configuration["name"], want)
				} else {
					child.Equal(nativeErr.Error(), wrappedErr.Error())
					child.Equal(nativeOut, "")
					child.Equal(wrappedOut, nativeOut)
					child.Contains(nativeLog, "@devcontainers/cli 0.91.0")
					child.Contains(wrappedLog, "@devcontainers/cli 0.91.0")
				}
			}
		})
	}
}
