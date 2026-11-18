package profileruntime_test

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/creack/pty"
	"github.com/jonathan-tyler/devcorator/tests/internal/labtest"
)

type modeProof struct {
	*labtest.Lab
	binary        string
	profile       string
	image         string
	portableImage string
	engine        string
}

// TestProfileModesRuntime traverses the built wrapper, native CLI and actual engine.
// Source-only selection tests remain useful but cannot establish installed content.
func TestProfileModesRuntime(t *testing.T) {
	l := labtest.Open(t, os.Getenv("PROFILE_PROOF_DIR")+"-modes", os.Getenv("TEST_RUN_PREFIX")+"-modes")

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

	binary := l.Binary(os.Getenv("PROFILE_BINARY"))
	base := "localhost/" + l.Owner + "-base:latest"
	projectImage := "localhost/" + l.Owner + "-project:latest"
	profileImage := "localhost/" + l.Owner + "-profile:latest"
	fixture := filepath.Join(l.Repo, "tests/profile-runtime/fixture")

	l.Run("base-build", "podman", "build", "--jobs=1", "--memory=512m", "-t", base, fixture)

	for _, image := range []struct{ ref, origin string }{{projectImage, "project-image"}, {profileImage, "portable-profile-image"}} {
		l.Run(image.origin+"-build", "podman", "build", "--jobs=1", "--memory=512m", "--build-arg", "BASE="+base,
			"--build-arg", "IDENTITY="+image.origin, "-t", image.ref, filepath.Join(fixture, "modes"))
		l.Run(image.origin+"-identity", "podman", "image", "inspect", image.ref)
	}

	t.Cleanup(func() {
		ids := strings.Fields(l.Cleanup("podman", "ps", "-aq", "--no-trunc", "--filter", "label=devcorator.mode-proof="+l.Owner))

		for _, id := range ids {
			l.Cleanup("podman", "rm", "-f", id)
			l.Equal(l.Cleanup("podman", "ps", "-aq", "--no-trunc", "--filter", "id="+id), "")
			t.Logf("removed owned disposable target %s", id)
		}

		for _, image := range []string{base, projectImage, profileImage} {
			l.Cleanup("podman", "image", "untag", image)
		}
	})

	images := strings.Fields(l.Run("images-before", "podman", "images", "--all", "--no-trunc", "--format", "{{.ID}}"))
	sentinel := strings.TrimSpace(l.Run("sentinel-create", "podman", "run", "-d", "--name", l.Owner+"-sentinel",
		"--label", "devcorator.mode-proof="+l.Owner, "--memory=128m", "--pids-limit=64", base, "sleep", "infinity"))

	l.Run("sentinel-write", "podman", "exec", sentinel, "sh", "-c", "printf 'preserved sentinel\\n' > /tmp/sentinel")
	l.Run("sentinel-before", "podman", "inspect", sentinel)

	t.Cleanup(func() {
		l.Equal(strings.TrimSpace(l.Run("sentinel-after", "podman", "exec", sentinel, "cat", "/tmp/sentinel")), "preserved sentinel")
		l.Equal(strings.TrimSpace(l.Run("sentinel-state", "podman", "inspect", "--format", "{{.State.Status}}", sentinel)), "running")
		after := l.Run("images-after", "podman", "images", "--all", "--no-trunc", "--format", "{{.ID}}")

		for _, image := range images {
			l.Contains(after, image)
		}
	})

	l.Copy(filepath.Join(fixture, "modes/profile"), l.Path("profiles/selected"))
	l.Copy(filepath.Join(fixture, "modes/assert.sh"), l.Path("caller/assert.sh"))
	l.Copy(filepath.Join(fixture, "modes/target-podman.sh"), l.Path("target-podman"))
	labtest.Must(t, os.Chmod(l.Path("target-podman"), 0700))
	l.Setenv("MODE_PROFILE_IMAGE", profileImage)
	l.Setenv("MODE_SUBJECT_NAME", l.Owner+"-initial")

	p := &modeProof{Lab: l, binary: binary, profile: l.Path("profiles/selected"), image: projectImage,
		portableImage: profileImage, engine: l.Path("target-podman")}

	imageConfig := p.project("image", fixture, false)
	buildConfig := p.project("build", fixture, true)

	p.protect("inputs", p.profile, l.Path("caller/image/.devcontainer"), l.Path("caller/build/.devcontainer"), l.Path("caller/build/context"))

	// Keep the caller distinct from either project, profile, config and container workspace.
	p.Lab = l.With(t)
	p.Repo = l.Path("caller")

	for _, scenario := range []struct {
		name, origin, workspace string
		options                 []string
	}{
		{"image", "project-image", "/project/image", []string{"--config", imageConfig}},
		{"build", "final-project-stage", "/project/build", []string{"--config", buildConfig}},
		{"portable", "portable-profile-image", "/workspaces/caller", []string{"--portable"}},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			child := *p
			child.Lab = p.With(t)
			child.Setenv("MODE_SUBJECT_NAME", l.Owner+"-"+scenario.name)
			child.exercise(scenario.name, scenario.origin, scenario.workspace, scenario.options)
		})
	}

	t.Run("Selection", p.selection)
	t.Run("Collection", p.collection)
}

func (p *modeProof) project(name, fixture string, build bool) string {
	project := p.Path("caller/" + name)
	config := "caller/" + name + "/.devcontainer/devcontainer.json"
	definition := map[string]any{
		"name": "Same project name", "image": p.image,
		"containerUser": "nonroot", "remoteUser": "nonroot", "updateRemoteUserUID": false,
		"workspaceFolder":   "/project/" + name,
		"workspaceMount":    "source=" + project + ",target=/project/" + name + ",type=bind",
		"initializeCommand": []string{"sh", "-c", "test -f .devcontainer/resource && printf 'initialize|%s\\n' \"$PWD\" > initialize-event"},
		"postCreateCommand": []string{"sh", "-c", "test -f .devcontainer/resource && printf '%s|%s|%s\\n' \"$(id -un)\" \"$HOME\" \"$PWD\" > create-event"},
		"waitFor":           "postCreateCommand",
		"features":          map[string]any{"./extra": map[string]string{"message": "project-wins"}},
	}

	if build {
		delete(definition, "image")
		definition["build"] = map[string]any{"context": "../context", "dockerfile": "Containerfile", "args": map[string]string{"BASE": p.image}, "options": []string{"--memory=512m", "--jobs=1"}}
		p.Write("caller/build/.devcontainer/resource", []byte("original relative hook resource\n"), 0600)
		p.Copy(filepath.Join(fixture, "modes/ProjectContainerfile"), p.Path("caller/build/.devcontainer/Containerfile"))
		p.Write("caller/build/context/build-resource", []byte("original relative build resource\n"), 0600)
	}

	p.JSON(config, definition)
	p.Copy(filepath.Join(fixture, "modes/extra"), p.Path("caller/"+name+"/.devcontainer/extra"))
	p.JSON("caller/"+name+"/.devcontainer/devcontainer-lock.json", map[string]any{"features": map[string]any{}})
	p.Write("caller/"+name+"/.devcontainer/resource", []byte("original relative hook resource\n"), 0600)
	p.Copy(filepath.Join(fixture, "modes/assert.sh"), filepath.Join(project, "assert.sh"))
	return p.Path(config)
}

func (p *modeProof) protect(name string, paths ...string) {
	before := p.Snapshot(paths...)

	p.JSON(name+"-before.json", before)
	p.T.Cleanup(func() {
		after := p.Snapshot(paths...)

		p.JSON(name+"-after.json", after)
		p.Equal(after, before)
	})
}

func (p *modeProof) exercise(name, origin, workspace string, options []string) {
	args := append([]string{"--profile", p.profile, "--docker-path", p.engine, "--docker-compose-path", "/usr/bin/false"}, options...)

	if name != "portable" {
		args = append(args, "--additional-features", `{"./extra":{"message":"additional-loses"}}`)
	}

	configuration := labtest.Decode[struct{ Configuration map[string]any }](p.T,
		[]byte(p.Run(name+"-configuration", p.binary, append([]string{"read-configuration"}, args...)...)))

	p.Equal(configuration.Configuration["workspaceFolder"], workspace)
	p.Run(name+"-build", p.binary, append([]string{"build"}, args...)...)

	up := append([]string{"up"}, args...)
	up = append(up, "--id-label", "devcontainer.local_folder="+p.localWorkspace(name), "--id-label", "devcorator.mode-proof="+p.Owner, "--buildkit=never")
	result := labtest.Decode[struct{ Outcome, ContainerID string }](p.T, []byte(p.Run(name+"-up", p.binary, up...)))

	p.Equal(result.Outcome, "success")
	p.Equal(len(result.ContainerID), 64)

	containers := labtest.Decode[[]labtest.Container](p.T, []byte(p.Run(name+"-independent-inspect", "podman", "inspect", result.ContainerID)))

	p.Equal(len(containers), 1)
	p.Equal(containers[0].ID, result.ContainerID)
	p.Equal(containers[0].Config.User, "nonroot")

	limits := labtest.Decode[[]struct {
		Name       string
		HostConfig struct {
			Memory, CpuQuota, PidsLimit int64
			SecurityOpt                 []string
		}
	}](p.T, []byte(p.Read(name+"-independent-inspect.json")))

	p.Equal(limits[0].Name, p.Owner+"-"+name)
	p.Equal(limits[0].HostConfig.Memory, int64(512*1024*1024))
	p.Equal(limits[0].HostConfig.CpuQuota, int64(100000))
	p.Equal(limits[0].HostConfig.PidsLimit, int64(128))
	p.Contains(strings.Join(limits[0].HostConfig.SecurityOpt, " "), "no-new-privileges")

	mounted := false

	for _, mount := range containers[0].Mounts {
		mounted = mounted || mount.Source == p.localWorkspace(name) && mount.Destination == workspace
		p.Equal(strings.Contains(mount.Destination, "podman.sock"), false)
		p.Equal(strings.Contains(mount.Destination, "docker.sock"), false)
	}

	p.Equal(mounted, true)
	p.Run(name+"-actual-image", "podman", "image", "inspect", containers[0].Image)

	installed := p.Run(name+"-installed", "podman", "exec", "--workdir", workspace, result.ContainerID, "sh", "assert.sh", origin)

	p.Contains(installed, "nonroot|/home/nonroot|"+workspace+"|"+origin)

	if name != "portable" {
		p.Equal(string(p.Read("caller/"+name+"/initialize-event")), "initialize|"+p.localWorkspace(name)+"\n")
		p.Equal(string(p.Read("caller/"+name+"/create-event")), "nonroot|/home/nonroot|"+workspace+"\n")
	}

	if name == "build" {
		p.Equal(p.Run("final-build-resource", "podman", "exec", result.ContainerID, "cat", "/usr/local/share/project-build-resource"), "original relative build resource\n")
	}

	// Reuse is observed independently and must not be counted as fresh installation.
	reused := labtest.Decode[struct{ ContainerID string }](p.T, []byte(p.Run(name+"-reuse", p.binary, up...)))

	p.Equal(reused.ContainerID, result.ContainerID)
	p.T.Logf("%s fresh target=%s workspace=%s origin=%s; second up reused same ID", name, result.ContainerID, workspace, origin)
}

func (p *modeProof) localWorkspace(name string) string {
	if name == "portable" {
		return p.Repo
	}

	return filepath.Join(p.Repo, name)
}

func (p *modeProof) selection(t *testing.T) {
	child := *p
	child.Lab = p.With(t)
	child.Setenv("MODE_SUBJECT_NAME", p.Owner+"-selection")
	child.JSON("settings/devcorator/config.jsonc", map[string]any{"profilesDirectory": "../../profiles"})
	child.protect("settings", child.Path("settings"))
	child.Run("collection-project", child.binary, "read-configuration", "--config", filepath.Join(child.Repo, "image/.devcontainer/devcontainer.json"))

	before := child.Run("selection-subjects-before", "podman", "ps", "-aq", "--no-trunc", "--filter", "label=devcontainer.local_folder="+p.Repo)
	child.Reject("ambiguous-mode", "multiple launch choices", child.binary, "up", "--profile", child.profile)
	child.Reject("contradictory-mode", "contradicts", child.binary, "up", "--portable", "--config", filepath.Join(child.Repo, "image/.devcontainer/devcontainer.json"))

	for _, scenario := range []struct{ name, fragment, mode, diagnostic string }{
		{"portable-only", `{"features":{},"image":"unused","customizations":{"devcorator":{"portableOnly":true}}}`, "--config", "portable-only"},
		{"missing-image", `{"features":{}}`, "--portable", "requires a usable profile image"},
	} {
		child.Write("rejected/"+scenario.name+"/devcontainer.json", []byte(scenario.fragment), 0600)
		args := []string{"up", "--profile", child.Path("rejected/" + scenario.name), scenario.mode}

		if scenario.mode == "--config" {
			args = append(args, filepath.Join(child.Repo, "image/.devcontainer/devcontainer.json"))
		}

		child.Reject(scenario.name, scenario.diagnostic, child.binary, args...)
	}

	// Both embedded selections run against the real admitted native CLI, not a replacement.
	child.JSON("profiles/zz second/devcontainer.json", map[string]any{"name": "Same profile name", "image": p.portableImage, "features": map[string]any{}, "customizations": map[string]any{"devcorator": map[string]bool{"portableOnly": true}}})
	child.protect("selection-profiles", child.Path("profiles"))
	child.terminal("portable-two-pickers", []string{"read-configuration"}, []string{"Select project configuration", "Select profile"}, []string{"\x1b[B\x1b[B\r", "\x1b[B\r"}, true, "/workspaces/caller")
	child.terminal("project-two-pickers", []string{"read-configuration"}, []string{"Select project configuration"}, []string{"\x1b[B\r"}, true, "/project/image")
	child.terminal("cancel-mode", []string{"up"}, []string{"Select project configuration"}, []string{"\x03"}, false, "")
	child.terminal("cancel-profile", []string{"up", "--portable"}, []string{"Select profile"}, []string{"\x03"}, false, "")
	child.Reject("ambiguous-profile", "multiple eligible profiles", child.binary, "up", "--portable")
	child.Equal(child.Run("selection-subjects-after", "podman", "ps", "-aq", "--no-trunc", "--filter", "label=devcontainer.local_folder="+p.Repo), before)
}

func (p *modeProof) collection(t *testing.T) {
	for _, scenario := range []string{"default", "relative", "absolute", "home", "explicit", "false", "true", "zero", "multiple", "all-portable"} {
		t.Run(scenario, func(t *testing.T) {
			child := *p
			child.Lab = p.With(t)
			base := "collections/" + scenario
			settings := child.Path(base + "/settings/devcorator")
			collection := filepath.Join(settings, "profiles")
			configuration := map[string]any{}
			profile := map[string]any{"image": p.portableImage, "features": map[string]any{}}
			args := []string{"read-configuration", "--portable"}
			diagnostic := ""

			child.Setenv("XDG_CONFIG_HOME", child.Path(base+"/settings"))

			switch scenario {
			case "relative":
				configuration["profilesDirectory"] = "../../alternate profiles"
				collection = child.Path(base + "/alternate profiles")
			case "absolute":
				collection = child.Path(base + "/absolute profiles")
				configuration["profilesDirectory"] = collection
			case "home":
				child.Setenv("XDG_CONFIG_HOME", "")
				child.Setenv("HOME", child.Path(base+"/home"))
				settings = child.Path(base + "/home/.config/devcorator")
				collection = filepath.Join(settings, "profiles")
			case "false", "true", "all-portable":
				profile["customizations"] = map[string]any{"devcorator": map[string]bool{"portableOnly": scenario != "false"}}
			case "zero":
				diagnostic = "no eligible profiles"
			case "multiple":
				diagnostic = "multiple eligible profiles"
			}

			if scenario == "all-portable" {
				args = []string{"read-configuration", "--config", filepath.Join(p.Repo, "image/.devcontainer/devcontainer.json")}
				diagnostic = "no eligible profiles"
			}

			data := labtest.Lab{T: t, Dir: settings}

			data.JSON("config.jsonc", configuration)
			labtest.Must(t, os.MkdirAll(collection, 0700))
			data.Dir = collection

			if scenario != "zero" {
				data.JSON("one/devcontainer.json", profile)
			}

			if scenario == "multiple" || scenario == "all-portable" {
				data.JSON("two/devcontainer.json", profile)
			}

			if scenario == "explicit" {
				relative, err := filepath.Rel(p.Repo, p.profile)

				labtest.Must(t, err)
				args = append(args, "--profile", relative)
			}

			before := child.Snapshot(settings, collection)

			if diagnostic != "" {
				child.Reject("collection-"+scenario, diagnostic, p.binary, args...)
			} else {
				result := labtest.Decode[struct{ Configuration map[string]any }](t,
					[]byte(child.Run("collection-"+scenario, p.binary, args...)))

				child.Equal(result.Configuration["image"], p.portableImage)
				child.Equal(result.Configuration["workspaceFolder"], "/workspaces/caller")
			}

			child.Equal(child.Snapshot(settings, collection), before)
		})
	}
}

func (p *modeProof) terminal(name string, arguments, prompts, keys []string, success bool, workspace string) {
	p.T.Helper()
	ctx, cancel := context.WithTimeout(labtest.Context(), 30*time.Second)

	defer cancel()

	master, slave, err := pty.Open()

	labtest.Must(p.T, err)
	defer master.Close()
	defer slave.Close()

	command := exec.CommandContext(ctx, p.binary, arguments...)
	command.Dir, command.Env = p.Repo, append(p.Env, "TERM=xterm-256color")
	command.Stdin, command.Stderr = slave, slave
	command.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true, Ctty: 0}

	var stdout bytes.Buffer

	command.Stdout = &stdout

	labtest.Must(p.T, command.Start())

	transcript := make(chan string, 1)

	go func() {
		var output strings.Builder
		buffer := make([]byte, 4096)
		next, scan := 0, 0

		for {
			count, readErr := master.Read(buffer)

			output.Write(buffer[:count])

			if next < len(prompts) && strings.Contains(output.String()[scan:], prompts[next]) {
				_, _ = io.WriteString(master, keys[next])
				next++
				scan = output.Len()
			}

			if readErr != nil {
				transcript <- output.String()
				return
			}
		}
	}()

	err = command.Wait()
	_ = slave.Close()
	text := <-transcript

	p.Write(name+".terminal.txt", []byte(text), 0600)
	p.Write(name+".json", stdout.Bytes(), 0600)
	p.Write(name+".command.txt", []byte(fmt.Sprintf("command=%q args=%q result=%v\n", p.binary, arguments, err)), 0600)
	p.Equal(err == nil, success)

	if success {
		result := labtest.Decode[struct{ Configuration map[string]any }](p.T, stdout.Bytes())

		p.Equal(result.Configuration["workspaceFolder"], workspace)

		if name == "portable-two-pickers" {
			p.Equal(len(result.Configuration["features"].(map[string]any)), 0)
			p.Contains(text, p.profile)
			p.Contains(text, p.Path("profiles/zz second"))
			p.Equal(strings.Index(text, prompts[0]) < strings.Index(text, prompts[1]), true)
		}
	} else {
		p.Equal(stdout.Len(), 0)
	}
}
