package profileruntime_test

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/creack/pty"
	"github.com/jonathan-tyler/devcorator/tests/internal/labtest"
)

func (p *applicationProof) selection(t *testing.T) {
	child := *p
	child.Lab = p.With(t)
	child.Repo = p.Path("caller")
	child.JSON("settings/devcorator/config.jsonc", map[string]any{"overlayProfilesDirectory": "../../overlay-profiles"})
	child.Copy(p.profile, p.Path("overlay-profiles/zz second"))
	child.protect("selection-profiles", child.Path("overlay-profiles"), child.Path("settings"))
	child.Write("selection-engine.argv", nil, 0600)
	child.Setenv("APPLICATION_ENGINE_TRACE", child.Path("selection-engine.argv"))
	before := child.Run("selection-subjects-before", "podman", "ps", "-aq", "--no-trunc", "--filter", "label=devcorator.application-proof="+p.Owner)
	image := child.Run("selection-image-before", "podman", "image", "inspect", "--format", "{{.Id}}", p.image)
	workspaces := child.Snapshot(child.Path("caller"))
	base := []string{"up", "--docker-path", p.engine, "--id-label", "devcorator.application-proof=" + p.Owner}
	args := append(append([]string{}, base...), "--pick")

	child.Reject("nonterminal", "terminal", p.binary, args...)
	child.terminal("cancel-config", args, []string{"Select project configuration"}, []string{"\x03"}, false)
	child.terminal("cancel-profile", append(args, "--config", p.Path("caller/image/.devcontainer/devcontainer.json")), []string{"Select overlay profile"}, []string{"\x03"}, false)

	for _, field := range []string{"image", "build", "customizations", "workspaceFolder"} {
		child.JSON("rejected/"+field+"/devcontainer.json", map[string]any{"features": map[string]any{}, field: "unsupported"})
		child.Reject("schema-"+field, field, p.binary, append(append([]string{}, base...),
			"--overlay", p.Path("rejected/"+field), "--config", p.Path("caller/image/.devcontainer/devcontainer.json"))...)
	}

	child.Equal(child.Run("selection-subjects-after", "podman", "ps", "-aq", "--no-trunc", "--filter", "label=devcorator.application-proof="+p.Owner), before)
	child.Equal(child.Run("selection-image-after", "podman", "image", "inspect", "--format", "{{.Id}}", p.image), image)
	child.Equal(child.Snapshot(child.Path("caller")), workspaces)
	child.Equal(len(child.Read("selection-engine.argv")), 0)

	// An explicit pair bypasses both selections but --pick still requires terminals.
	out, text := child.terminal("explicit-bypass", []string{"read-configuration", "--pick", "--overlay", p.profile, "--config", p.Path("caller/image/.devcontainer/devcontainer.json")}, nil, nil, true)
	config := labtest.Decode[struct{ Configuration map[string]any }](t, out)

	child.Equal(config.Configuration["workspaceFolder"], "/project/image")
	child.Equal(strings.Contains(text, "Select "), false)
	child.Reject("explicit-nonterminal", "terminal", p.binary, "read-configuration", "--pick", "--overlay", p.profile, "--config", p.Path("caller/image/.devcontainer/devcontainer.json"))

	// Pick from a deliberately bounded duplicate-name collection, then observe the fresh target.
	selection := p.Path("selection")
	data := labtest.Lab{T: t, Dir: selection}

	data.JSON("a/.devcontainer/devcontainer.json", map[string]any{"name": "Same project name", "image": p.image})
	data.JSON(".hidden/.devcontainer.json", map[string]any{"image": p.image})
	data.JSON(".ignored/.devcontainer.json", map[string]any{"image": p.image})
	data.JSON(".git/shadow/.devcontainer.json", map[string]any{"image": p.image})
	data.Write(".gitignore", []byte(".ignored/\n"), 0600)
	data.Write("broken/.devcontainer.json", []byte("{\"image\":[]}"), 0600)
	labtest.Must(t, os.Symlink(p.Path("caller/image"), selection+"/linked"))
	chosen := child.definition("chosen", false, false)
	child.Copy(p.Path("caller/chosen/.devcontainer"), selection+"/b/.devcontainer")
	child.Copy(p.fixture+"/application/assert.sh", selection+"/b/assert.sh")
	chosen.config, chosen.project, chosen.name = selection+"/b/.devcontainer/devcontainer.json", selection+"/b", "chosen"
	child.Repo = selection
	child.Setenv("APPLICATION_SUBJECT_NAME", p.Owner+"-chosen")
	up := []string{"up", "--pick", "--docker-path", p.engine, "--docker-compose-path", "/usr/bin/false", "--id-label", "devcorator.application-proof=" + p.Owner, "--id-label", "devcontainer.local_folder=" + chosen.project, "--buildkit=never"}
	result, transcript := child.terminal("chosen-up", up, []string{"Select project configuration", "Select overlay profile"}, []string{"\x1b[B\x1b[B\x1b[B\r", "\r"}, true)
	launched := labtest.Decode[struct{ Outcome, ContainerID string }](t, result)

	child.Equal(launched.Outcome, "success")
	child.Contains(transcript, selection+"/a/.devcontainer/devcontainer.json")
	child.Contains(transcript, chosen.config)
	child.Contains(transcript, p.profile)
	child.Contains(transcript, p.Path("overlay-profiles/zz second"))
	child.Contains(transcript, selection+"/.hidden/.devcontainer.json")
	child.Contains(transcript, selection+"/.ignored/.devcontainer.json")
	child.Contains(transcript, "ignored project candidate")
	child.Equal(strings.Contains(transcript, "/.git/shadow/"), false)
	child.Equal(strings.Contains(transcript, "/linked/"), false)
	child.Equal(strings.Index(transcript, "Select project configuration") < strings.Index(transcript, "Select overlay profile"), true)
	child.observe(chosen, launched.ContainerID)
	child.Equal(len(child.Read("selection-engine.argv")) > 0, true)

	// One candidate selects without a UI; zero candidates fails without delegating.
	child.Repo = p.Path("one-project")
	data.Dir = child.Repo

	data.JSON(".devcontainer.json", map[string]any{"image": p.image})
	child.terminal("one-config", []string{"read-configuration", "--pick", "--overlay", p.profile}, nil, nil, true)
	child.Repo = p.Path("zero-projects")
	labtest.Must(t, os.Mkdir(child.Repo, 0700))
	_, text = child.terminal("zero-config", []string{"up", "--pick", "--overlay", p.profile}, nil, nil, false)

	child.Contains(text, "no eligible project configurations")
}

// terminal keeps native stdout separate from the actual embedded picker's stdin/stderr PTY.
func (p *applicationProof) terminal(name string, arguments, prompts, keys []string, success bool) ([]byte, string) {
	p.T.Helper()
	ctx, cancel := context.WithTimeout(labtest.Context(), 2*time.Minute)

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
	started := time.Now().UTC()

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
	p.Write(name+".command.txt", []byte(fmt.Sprintf("start=%s finish=%s elapsed=%s cwd=%q command=%q args=%q result=%v\n", started.Format(time.RFC3339), time.Now().UTC().Format(time.RFC3339), time.Since(started), p.Repo, p.binary, arguments, err)), 0600)
	p.Equal(err == nil, success)

	if !success {
		p.Equal(stdout.Len(), 0)
	}

	return stdout.Bytes(), text
}
