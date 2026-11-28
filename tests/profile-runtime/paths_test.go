package profileruntime_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jonathan-tyler/devcorator/tests/internal/labtest"
)

// pathDefinition gives each original definition independently readable resource bytes.
func (p *applicationProof) pathDefinition(name, project, config string) definition {
	d := definition{name: name, config: config, project: project, workspace: "/selected/" + name}
	data := labtest.Lab{T: p.T, Dir: filepath.Dir(config)}
	feature := "./feature"
	lockfile := "devcontainer-lock.json"

	// The admitted native CLI requires local Features beneath .devcontainer, even for flat configs.
	if filepath.Base(config) == ".devcontainer.json" {
		feature = "./.devcontainer/root-feature"
		lockfile = ".devcontainer-lock.json"
	}

	runArgs := []string{"--label=devcorator.application-proof=" + p.Owner}

	if name == "caller-relative" {
		runArgs = append(runArgs, "--userns=keep-id")
	}

	data.Copy(filepath.Join(p.fixture, "paths/feature"), data.Path(feature))
	data.Write(filepath.Join(feature, "payload"), []byte("definition bytes: "+name+"\n"), 0600)
	data.Write("context with spaces/build-resource", []byte("build bytes: "+name+"\n"), 0600)
	data.Write("adjacent resource", []byte("adjacent bytes: "+name+"\n"), 0600)
	data.Copy(filepath.Join(p.fixture, "application/ProjectContainerfile"), data.Path("Containerfile"))
	data.JSON(lockfile, map[string]any{"features": map[string]any{}})
	data.JSON(filepath.Base(config), map[string]any{
		"name": "Same display name",
		"build": map[string]any{"context": "context with spaces", "dockerfile": "Containerfile",
			"args": map[string]string{"BASE": p.image}, "options": []string{"--memory=512m", "--jobs=1"}},
		"containerUser": "nonroot", "remoteUser": "nonroot", "updateRemoteUserUID": false,
		"workspaceFolder":   d.workspace,
		"workspaceMount":    "source=${localWorkspaceFolder},target=" + d.workspace + ",type=bind",
		"containerEnv":      map[string]string{"SELECTED_CONFIG": name, "PROJECT_SOURCE": "${localWorkspaceFolder}"},
		"mounts":            []string{"source=" + data.Path("adjacent resource") + ",target=/adjacent-resource,type=bind,readonly"},
		"runArgs":           runArgs,
		"features":          map[string]any{feature: map[string]string{"kind": "definition"}},
		"initializeCommand": []string{"sh", "-c", "printf '%s|%s\\n' '" + name + "' \"$PWD\" >> '" + p.Path("path-hooks") + "'"},
	})

	labtest.Must(p.T, os.MkdirAll(project, 0700))
	p.JSON(name+"-original-paths.json", d.paths(p.profile, p.Repo))
	return d
}

func (p *applicationProof) pathProfile(folder string) {
	data := labtest.Lab{T: p.T, Dir: folder}

	data.Copy(filepath.Join(p.fixture, "paths/feature"), data.Path("feature"))
	data.Write("feature/payload", []byte("original profile-local bytes\n"), 0600)
	data.JSON("devcontainer.json", map[string]any{"features": map[string]any{"./feature": map[string]any{}}})
}

func (p *applicationProof) pathArgs(d definition) []string {
	return []string{"--config", d.config, "--workspace-folder", d.project, "--docker-path", p.engine, "--docker-compose-path", "/usr/bin/false"}
}

func (p *applicationProof) pathConfiguration(name, program string, args []string, d definition) {
	out := p.Run(name, program, append([]string{"read-configuration"}, args...)...)
	p.checkPathConfiguration([]byte(out), d)
}

func (p *applicationProof) checkPathConfiguration(out []byte, d definition) {
	configuration := labtest.Decode[struct {
		Configuration struct {
			WorkspaceFolder string
			ContainerEnv    map[string]string
		}
	}](p.T, out)

	p.Equal(configuration.Configuration.WorkspaceFolder, d.workspace)
	p.Equal(configuration.Configuration.ContainerEnv["SELECTED_CONFIG"], d.name)
	p.Equal(configuration.Configuration.ContainerEnv["PROJECT_SOURCE"], d.project)
}

// observePath queries the returned exact ID through Podman, never through wrapper selection.
func (p *applicationProof) observePath(name string, d definition, id string, profile bool) {
	p.Equal(len(id), 64)
	containers := labtest.Decode[[]labtest.Container](p.T, []byte(p.Run(name+"-inspect", "podman", "inspect", id)))

	p.Equal(len(containers), 1)
	p.Equal(containers[0].ID, id)
	p.Equal(containers[0].Config.User, "nonroot")
	p.Equal(containers[0].Config.Labels["devcorator.application-proof"], p.Owner)
	p.Equal(containers[0].Config.Labels["devcontainer.local_folder"], d.project)
	p.Equal(containers[0].Config.Labels["devcontainer.config_file"], d.config)

	mounted := false

	for _, mount := range containers[0].Mounts {
		mounted = mounted || mount.Source == d.project && mount.Destination == d.workspace
		p.Equal(strings.Contains(mount.Destination, "podman.sock") || strings.Contains(mount.Destination, "docker.sock"), false)
	}

	p.Equal(mounted, true)
	identity := p.Run(name+"-identity", "podman", "exec", "--workdir", d.workspace, id, "sh", "-c", `printf '%s|%s|%s\n' "$SELECTED_CONFIG" "$PROJECT_SOURCE" "$PWD"`)

	p.Equal(identity, d.name+"|"+d.project+"|"+d.workspace+"\n")
	p.Equal(p.Run(name+"-build-bytes", "podman", "exec", id, "cat", "/usr/local/share/project-build-resource"), "build bytes: "+d.name+"\n")
	p.Equal(p.Run(name+"-adjacent-bytes", "podman", "exec", id, "cat", "/adjacent-resource"), "adjacent bytes: "+d.name+"\n")
	p.Equal(p.Run(name+"-definition-bytes", "podman", "exec", id, "cat", "/usr/local/share/path-proof/definition"), "definition bytes: "+d.name+"\n")

	if profile {
		p.Equal(p.Run(name+"-profile-bytes", "podman", "exec", id, "cat", "/usr/local/share/path-proof/profile"), "original profile-local bytes\n")
	} else {
		p.Run(name+"-no-profile", "podman", "exec", id, "test", "!", "-e", "/usr/local/share/path-proof/profile")
	}

	if d.name == "caller-relative" {
		p.observePathMounts(id)
	}

	p.Run(name+"-image", "podman", "image", "inspect", containers[0].Image)
	p.Run(name+"-remove", "podman", "rm", "-f", id)
	p.Equal(p.Run(name+"-absent", "podman", "ps", "-aq", "--no-trunc", "--filter", "id="+id), "")
}

func (p *applicationProof) observePathMounts(id string) {
	mounts := labtest.Decode[[]struct {
		Type, Source, Destination string
		RW                        bool
	}](p.T, []byte(p.Run("caller-relative-mounts", "podman", "inspect", "--format", "{{json .Mounts}}", id)))

	sources := map[string]string{}

	for _, mount := range mounts {
		switch mount.Destination {
		case "/proof-ro", "/proof-rw":
			p.Equal(mount.Type, "bind")
			p.Equal(mount.RW, mount.Destination == "/proof-rw")
			sources[mount.Destination] = mount.Source
		}
	}

	p.Equal(sources, map[string]string{"/proof-ro": p.Path("path-mounts/readonly"), "/proof-rw": p.Path("path-mounts/writable")})
	p.Equal(p.Run("caller-readonly-bytes", "podman", "exec", id, "cat", "/proof-ro/marker"), "readonly bytes\n")
	_, diagnostics, err := p.Command(labtest.Context(), "caller-readonly-write", "podman", "exec", id, "touch", "/proof-ro/New")

	p.Equal(err != nil, true)
	p.Contains(diagnostics, "Read-only file system")
	p.Run("caller-writable-write", "podman", "exec", id, "sh", "-c", "printf 'target wrote these bytes\\n' > /proof-rw/marker")
	p.Equal(string(p.Read("path-mounts/writable/marker")), "target wrote these bytes\n")
}

func (p *applicationProof) pathUp(name, program string, args []string, d definition, profile, terminal bool, prompts, keys []string) string {
	p.Setenv("APPLICATION_SUBJECT_NAME", p.Owner+"-"+name)
	up := append([]string{"up"}, args...)
	up = append(up, "--buildkit=never")
	var out []byte
	var text string

	if terminal {
		out, text = p.terminal(name, up, prompts, keys, true)
	} else {
		out = []byte(p.Run(name, program, up...))
	}

	result := labtest.Decode[struct{ Outcome, ContainerID string }](p.T, out)

	p.Equal(result.Outcome, "success")
	p.observePath(name, d, result.ContainerID, profile)
	return text
}

func (p *applicationProof) callerPaths(t *testing.T) {
	child := *p
	child.Lab = p.With(t)
	child.Repo = p.Path("caller-paths/unrelated caller")
	child.profile = p.Path("caller-paths/overlay profile with spaces")

	child.pathProfile(child.profile)
	child.Write("path-mounts/readonly/marker", []byte("readonly bytes\n"), 0644)
	labtest.Must(t, os.Mkdir(p.Path("path-mounts/writable"), 0700))
	overlay := labtest.Lab{T: t, Dir: child.profile}

	overlay.JSON("devcontainer.json", map[string]any{
		"features": map[string]any{"./feature": map[string]any{}},
		"mounts": []any{
			"source=" + p.Path("path-mounts/readonly") + ",target=/proof-ro,type=bind,readonly",
			map[string]string{"source": p.Path("path-mounts/writable"), "target": "/proof-rw", "type": "bind"},
		},
	})

	d := child.pathDefinition("caller-relative", p.Path("caller-paths/project area/project workspace"), filepath.Join(child.Repo, "definitions with spaces/.devcontainer/named config/devcontainer.json"))
	labtest.Must(t, os.MkdirAll(child.Repo, 0700))
	configArg := "./definitions with spaces/.devcontainer/named config/devcontainer.json"
	workspaceArg := "../project area/project workspace"
	profileArg := "../overlay profile with spaces"

	// Competing bases contain valid but observably wrong definitions and payloads.
	for index, base := range []string{child.Repo, d.project, filepath.Dir(d.config), child.profile} {
		data := labtest.Lab{T: t, Dir: base}

		data.JSON(".devcontainer.json", map[string]any{"image": p.image, "name": "wrong default"})

		if base != child.Repo {
			data.JSON(configArg, map[string]any{"image": p.image, "name": "wrong config base"})
		}

		if filepath.Clean(filepath.Join(base, workspaceArg)) != d.project {
			data.JSON(workspaceArg+"/.devcontainer.json", map[string]any{"image": p.image, "name": "wrong workspace base"})
		}

		if filepath.Clean(filepath.Join(base, profileArg)) != child.profile {
			data.JSON(profileArg+"/devcontainer.json", map[string]any{"features": map[string]any{}})
		}

		if base != filepath.Dir(d.config) && base != child.profile {
			data.Copy(filepath.Join(p.fixture, "paths/feature"), data.Path("feature"))
			data.Write("feature/payload", []byte(fmt.Sprintf("wrong resource base %d\n", index)), 0600)
			data.Write("context with spaces/build-resource", []byte("wrong build base\n"), 0600)
		}
	}

	child.protect("caller-paths-sources", p.Path("caller-paths"), p.Path("settings"), p.Path("path-mounts/readonly"))
	child.JSON("caller-relative-arguments.json", map[string]string{"caller": child.Repo, "config": configArg, "workspace": workspaceArg, "overlay": profileArg})
	child.Setenv("APPLICATION_SUBJECT_NAME", p.Owner+"-caller-build")
	args := []string{"--config", configArg, "--workspace-folder", workspaceArg, "--overlay", profileArg, "--docker-path", p.engine, "--docker-compose-path", "/usr/bin/false"}

	child.pathConfiguration("caller-relative-configuration", p.binary, args, d)
	built := labtest.Decode[struct{ ImageName []string }](t, []byte(child.Run("caller-relative-build", p.binary, append([]string{"build"}, args...)...)))

	child.Equal(len(built.ImageName) > 0, true)
	child.Equal(child.Run("caller-build-image-bytes", "podman", "run", "--rm", "--name", p.Owner+"-caller-build-read", "--label", "devcorator.application-proof="+p.Owner,
		"--memory=128m", "--pids-limit=64", "--security-opt=no-new-privileges", "--entrypoint", "cat", built.ImageName[0], "/usr/local/share/project-build-resource"), "build bytes: caller-relative\n")
	child.pathUp("caller-relative-up", p.binary, args, d, true, false, nil, nil)
	child.Contains(string(child.Read("path-hooks")), "caller-relative|"+d.project+"\n")
	child.Write("caller-relative-hooks.txt", child.Read("path-hooks"), 0600)
}

func (p *applicationProof) mixedPaths(t *testing.T) {
	child := *p
	child.Lab = p.With(t)
	child.Repo = p.Path("mixed-paths/projects")
	child.profile = p.Path("mixed-paths/overlay-profiles/selected profile")

	child.pathProfile(child.profile)
	child.pathProfile(p.Path("mixed-paths/overlay-profiles/zz other profile"))
	child.Write("mixed-paths/overlay-profiles/zz other profile/feature/payload", []byte("other profile-local bytes\n"), 0600)
	child.Setenv("XDG_CONFIG_HOME", p.Path("mixed-paths/settings"))
	child.JSON("mixed-paths/settings/devcorator/config.jsonc", map[string]any{"overlayProfilesDirectory": "../../overlay-profiles"})
	project := filepath.Join(child.Repo, "project one")
	paths := []string{".devcontainer/alpha config/devcontainer.json", ".devcontainer/devcontainer.json", ".devcontainer/zeta config/devcontainer.json", ".devcontainer.json"}
	definitions := make([]definition, 0, 5)

	for index, path := range paths {
		definitions = append(definitions, child.pathDefinition(fmt.Sprintf("mixed-%d", index), project, filepath.Join(project, path)))
	}

	other := filepath.Join(child.Repo, "project two with spaces")
	definitions = append(definitions, child.pathDefinition("mixed-4", other, filepath.Join(other, ".devcontainer.json")))
	child.protect("mixed-paths-sources", p.Path("mixed-paths"))
	child.mixedNoEffect(definitions)

	// Direct native explicit lookup is an independent oracle for every simultaneous candidate.
	for index, d := range definitions {
		args := child.pathArgs(d)

		child.pathConfiguration(fmt.Sprintf("mixed-native-explicit-%d", index), "devcontainer", args, d)
		child.pathConfiguration(fmt.Sprintf("mixed-wrapper-explicit-%d", index), p.binary, append(args, "--overlay", child.profile), d)
	}

	for _, index := range []int{0, 3, 4} {
		d := definitions[index]
		args := []string{"--pick", "--overlay", child.profile, "--docker-path", p.engine, "--docker-compose-path", "/usr/bin/false"}
		text := child.pathUp(fmt.Sprintf("mixed-picked-%d", index), p.binary, args, d, true, true,
			[]string{"Select project configuration"}, []string{strings.Repeat("\x1b[B", index) + "\r"})

		for _, candidate := range definitions {
			child.Contains(text, candidate.config)
			child.Contains(text, "workspace \""+candidate.project+"\"")
		}

		child.Equal(strings.Contains(text, "Select overlay profile"), false)
		child.pathUp(fmt.Sprintf("mixed-native-up-%d", index), "devcontainer", child.pathArgs(d), d, false, false, nil, nil)
	}

	// Explicit config bypasses only the project prompt; select a profile in the real terminal.
	d := definitions[2]
	text := child.pathUp("mixed-profile-picked", p.binary, append(child.pathArgs(d), "--pick"), d, true, true,
		[]string{"Select overlay profile"}, []string{"\r"})

	child.Contains(text, child.profile)
	child.Equal(strings.Contains(text, "Select project configuration"), false)
	child.mixedDefault(definitions[1])
}

func (p *applicationProof) mixedDefault(d definition) {
	args := []string{"--workspace-folder", d.project, "--docker-path", p.engine, "--docker-compose-path", "/usr/bin/false"}

	p.pathConfiguration("mixed-native-default", "devcontainer", args, d)
	p.pathUp("mixed-native-default-up", "devcontainer", args, d, false, false, nil, nil)

	for _, profile := range []bool{false, true} {
		selected := append([]string{}, args...)

		if profile {
			selected = append(selected, "--overlay", p.profile)
		}

		name := fmt.Sprintf("mixed-default-profile-%t", profile)

		p.pathConfiguration(name, p.binary, selected, d)
		out, text := p.terminal(name+"-terminal", append([]string{"read-configuration"}, selected...), nil, nil, true)

		p.checkPathConfiguration(out, d)
		p.Equal(strings.Contains(text, "Select "), false)
		text = p.pathUp(name+"-up", p.binary, selected, d, profile, profile, nil, nil)

		p.Equal(strings.Contains(text, "Select "), false)
	}
}

func (p *applicationProof) mixedNoEffect(definitions []definition) {
	p.Write("mixed-engine.argv", nil, 0600)
	p.Write("path-hooks", nil, 0600)
	p.Setenv("APPLICATION_ENGINE_TRACE", p.Path("mixed-engine.argv"))
	before := p.Snapshot(p.Path("mixed-paths"))
	subjects := p.Run("mixed-subjects-before", "podman", "ps", "-aq", "--no-trunc", "--filter", "label=devcorator.application-proof="+p.Owner)
	images := p.Run("mixed-images-before", "podman", "images", "--all", "--no-trunc", "--format", "{{.ID}}")
	args := []string{"up", "--pick", "--docker-path", p.engine}

	p.Reject("mixed-nonterminal", "terminal", p.binary, args...)
	p.terminal("mixed-cancel-project", args, []string{"Select project configuration"}, []string{"\x03"}, false)
	p.terminal("mixed-cancel-profile", append(args, "--config", definitions[0].config), []string{"Select overlay profile"}, []string{"\x03"}, false)
	p.Reject("mixed-explicit-nonterminal", "terminal", p.binary, "up", "--pick", "--config", definitions[0].config, "--overlay", p.profile, "--docker-path", p.engine)
	p.Equal(p.Snapshot(p.Path("mixed-paths")), before)
	p.JSON("mixed-no-effect-before.json", before)
	p.JSON("mixed-no-effect-after.json", p.Snapshot(p.Path("mixed-paths")))
	p.Equal(len(p.Read("mixed-engine.argv")), 0)
	p.Equal(len(p.Read("path-hooks")), 0)
	p.Write("mixed-no-effect-engine.argv", p.Read("mixed-engine.argv"), 0600)
	p.Write("mixed-no-effect-hooks.txt", p.Read("path-hooks"), 0600)
	p.Equal(p.Run("mixed-subjects-after", "podman", "ps", "-aq", "--no-trunc", "--filter", "label=devcorator.application-proof="+p.Owner), subjects)
	p.Equal(p.Run("mixed-images-after", "podman", "images", "--all", "--no-trunc", "--format", "{{.ID}}"), images)
}
