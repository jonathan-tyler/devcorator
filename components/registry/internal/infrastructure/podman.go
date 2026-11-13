package infrastructure

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"

	registryapp "github.com/jonathan-tyler/devcorator/applications/registry"
	"github.com/jonathan-tyler/devcorator/components/registry/internal/core"
)

type Podman struct{}

func (p Podman) command(ctx context.Context, args ...string) ([]byte, error) {
	output, err := exec.CommandContext(ctx, "podman", args...).CombinedOutput()

	if err != nil {
		return nil, fmt.Errorf("podman %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(string(output)))
	}

	return output, nil
}

func (p Podman) exists(ctx context.Context, kind, name string) (bool, error) {
	err := exec.CommandContext(ctx, "podman", kind, "exists", name).Run()

	if exit, ok := err.(*exec.ExitError); ok && exit.ExitCode() == 1 {
		return false, nil
	}

	if err != nil {
		return false, fmt.Errorf("podman %s exists %s: %w", kind, name, err)
	}

	return true, nil
}

func (p Podman) Rootless(ctx context.Context) error {
	if os.Geteuid() == 0 {
		return fmt.Errorf("registry management requires a non-root user and rootless Podman")
	}

	output, err := p.command(ctx, "info", "--format", "{{.Host.Security.Rootless}}")

	if err != nil {
		return err
	}

	if strings.TrimSpace(string(output)) != "true" {
		return fmt.Errorf("registry management requires rootless Podman; do not use privileged/rootful operation or change socket permissions")
	}

	return nil
}

func (p Podman) Image(ctx context.Context, i core.Instance) (core.Image, error) {
	exists, err := p.exists(ctx, "image", i.Image())

	if err != nil || !exists {
		return core.Image{}, err
	}

	output, err := p.command(ctx, "image", "inspect", i.Image())

	if err != nil {
		return core.Image{}, err
	}

	var images []struct {
		ID     string
		Labels map[string]string
	}

	if err := json.Unmarshal(output, &images); err != nil || len(images) != 1 {
		return core.Image{}, fmt.Errorf("decode registry image inspection: %s", output)
	}

	return core.Image{ID: images[0].ID, Labels: images[0].Labels}, nil
}

func (p Podman) Build(ctx context.Context, i core.Instance) error {
	directory, err := os.MkdirTemp("", "devcorator-registry-build-")

	if err != nil {
		return err
	}

	defer os.RemoveAll(directory)
	err = fs.WalkDir(registryapp.Resources, ".", func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}

		target := filepath.Join(directory, path)

		if entry.IsDir() {
			return os.MkdirAll(target, 0755)
		}

		content, err := registryapp.Resources.ReadFile(path)

		if err != nil {
			return err
		}

		return os.WriteFile(target, content, 0644)
	})

	if err != nil {
		return fmt.Errorf("materialize registry build context: %w", err)
	}

	_, err = p.command(ctx, "build", "--layers=true", "--memory=1g", "--jobs=1", "--label", core.ApplicationLabel+"="+core.Application, "--tag", i.Image(), directory)
	return err
}

func (p Podman) Container(ctx context.Context, i core.Instance) (core.Container, error) {
	exists, err := p.exists(ctx, "container", i.ContainerName)

	if err != nil || !exists {
		return core.Container{}, err
	}

	output, err := p.command(ctx, "container", "inspect", i.ContainerName)

	if err != nil {
		return core.Container{}, err
	}

	var containers []struct {
		ID     string
		Image  string
		State  struct{ Running, Paused bool }
		Config struct {
			Labels     map[string]string
			User       string
			Entrypoint []string
			Cmd        []string
			Env        []string
		}
		HostConfig struct {
			Privileged     bool
			ReadonlyRootfs bool
			PortBindings   map[string][]struct{ HostIP, HostPort string }
		}
		Mounts []struct{ Type, Name, Destination string }
	}

	if err := json.Unmarshal(output, &containers); err != nil || len(containers) != 1 {
		return core.Container{}, fmt.Errorf("decode registry container inspection: %s", output)
	}

	c := containers[0]
	ports := c.HostConfig.PortBindings
	bindings := ports["5000/tcp"]
	matching := !c.HostConfig.Privileged && c.HostConfig.ReadonlyRootfs &&
		c.Config.User == "65532:65532" &&
		reflect.DeepEqual(c.Config.Entrypoint, []string{"registry"}) &&
		reflect.DeepEqual(c.Config.Cmd, []string{"serve", "/etc/distribution/config.yml"}) &&
		len(ports) == 1 && len(bindings) == 1 &&
		bindings[0].HostIP == "127.0.0.1" && bindings[0].HostPort == strconv.Itoa(i.Port) &&
		len(c.Mounts) == 1 && c.Mounts[0].Type == "volume" &&
		c.Mounts[0].Name == i.DataVolume && c.Mounts[0].Destination == "/var/lib/registry"

	for _, variable := range c.Config.Env {
		if strings.HasPrefix(variable, "REGISTRY_") {
			matching = false
		}
	}

	return core.Container{ID: c.ID, ImageID: c.Image, Running: c.State.Running || c.State.Paused, Labels: c.Config.Labels, Configuration: matching}, nil
}

func (p Podman) Volume(ctx context.Context, i core.Instance) (map[string]string, bool, error) {
	exists, err := p.exists(ctx, "volume", i.DataVolume)

	if err != nil || !exists {
		return nil, exists, err
	}

	output, err := p.command(ctx, "volume", "inspect", i.DataVolume)

	if err != nil {
		return nil, true, err
	}

	var volumes []struct {
		Labels  map[string]string
		Driver  string
		Options map[string]string
	}

	if err := json.Unmarshal(output, &volumes); err != nil || len(volumes) != 1 {
		return nil, true, fmt.Errorf("decode registry volume inspection: %s", output)
	}

	if volumes[0].Driver != "local" || len(volumes[0].Options) != 0 {
		return nil, true, fmt.Errorf("volume/configuration collision: %s is not plain local filesystem storage", i.DataVolume)
	}

	return volumes[0].Labels, true, nil
}

func (p Podman) CreateVolume(ctx context.Context, i core.Instance) error {
	_, err := p.command(ctx, "volume", "create", "--label", core.OwnerLabel+"="+i.ContainerName, i.DataVolume)
	return err
}

func (p Podman) Create(ctx context.Context, i core.Instance, image string) error {
	_, err := p.command(ctx, "create", "--name", i.ContainerName,
		"--label", core.OwnerLabel+"="+i.ContainerName,
		"--label", core.ConfigLabel+"="+i.Configuration(),
		"--user=65532:65532", "--read-only", "--cap-drop=all", "--security-opt=no-new-privileges",
		"--cpus=1", "--memory=256m", "--pids-limit=128",
		"--publish", fmt.Sprintf("127.0.0.1:%d:5000", i.Port),
		"--mount", "type=volume,src="+i.DataVolume+",dst=/var/lib/registry", image)
	return err
}

func (p Podman) Start(ctx context.Context, id string) error {
	_, err := p.command(ctx, "start", id)
	return err
}

func (p Podman) Stop(ctx context.Context, id string) error {
	_, err := p.command(ctx, "stop", "--time=10", id)
	return err
}

func (p Podman) Remove(ctx context.Context, id string) error {
	_, err := p.command(ctx, "rm", id)
	return err
}
