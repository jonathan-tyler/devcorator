package core

import (
	"context"
	"crypto/sha256"
	"fmt"
	"regexp"
	"time"
)

const OwnerLabel = "io.devcorator.registry.owner"
const ConfigLabel = "io.devcorator.registry.configuration"
const ApplicationLabel = "io.devcorator.registry.application"
const Application = "distribution-3.1.2-v1"

type Instance struct {
	Port          int
	ContainerName string
	DataVolume    string
}

func (i Instance) Validate() error {
	name := regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,62}$`)

	if i.Port < 1 || i.Port > 65535 {
		return fmt.Errorf("port must be between 1 and 65535")
	}

	if !name.MatchString(i.ContainerName) || !name.MatchString(i.DataVolume) {
		return fmt.Errorf("container-name and data-volume must be 1–63 letters, digits, dots, underscores or hyphens, starting with a letter or digit")
	}

	return nil
}

func (i Instance) Endpoint() string { return fmt.Sprintf("http://localhost:%d", i.Port) }
func (i Instance) Image() string    { return "localhost/devcorator-registry:" + i.ContainerName }

func (i Instance) Configuration() string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprintf("%s:%d:%s:%s", Application, i.Port, i.ContainerName, i.DataVolume))))
}

type Image struct {
	ID     string
	Labels map[string]string
}

type Container struct {
	ID            string
	ImageID       string
	Running       bool
	Labels        map[string]string
	Configuration bool
}

type Engine interface {
	Rootless(context.Context) error
	Image(context.Context, Instance) (Image, error)
	Build(context.Context, Instance) error
	Container(context.Context, Instance) (Container, error)
	Volume(context.Context, Instance) (map[string]string, bool, error)
	CreateVolume(context.Context, Instance) error
	Create(context.Context, Instance, string) error
	Start(context.Context, string) error
	Stop(context.Context, string) error
	Remove(context.Context, string) error
}

type Readiness interface {
	Ready(context.Context, string) bool
	Wait(context.Context, string) error
}

type Report struct {
	State       string
	Instance    Instance
	ContainerID string
	ImageID     string
	ManagedID   string
}

type RegistryComponentApplication struct {
	Engine    Engine
	Readiness Readiness
}

func (s RegistryComponentApplication) managedImage(ctx context.Context, i Instance) (Report, Image, error) {
	r := Report{Instance: i}

	if err := i.Validate(); err != nil {
		return r, Image{}, err
	}

	if err := s.Engine.Rootless(ctx); err != nil {
		return r, Image{}, err
	}

	image, err := s.Engine.Image(ctx, i)

	if err != nil {
		return r, Image{}, err
	}

	if image.ID != "" && image.Labels[ApplicationLabel] != Application {
		return r, image, fmt.Errorf("image collision: %s is not a managed registry image; leave it unchanged", i.Image())
	}

	r.ManagedID = image.ID
	return r, image, nil
}

func (s RegistryComponentApplication) Build(ctx context.Context, i Instance) (Report, error) {
	r, _, err := s.managedImage(ctx, i)

	if err != nil {
		return r, err
	}

	if err := s.Engine.Build(ctx, i); err != nil {
		return r, err
	}

	built, err := s.Engine.Image(ctx, i)
	r.ManagedID = built.ID
	r.State = "built"
	return r, err
}

type observation struct {
	report       Report
	image        Image
	container    Container
	volumeExists bool
}

// Observe validates shared ownership and configuration before any lifecycle operation.
func (s RegistryComponentApplication) observe(ctx context.Context, i Instance) (observation, error) {
	r, image, err := s.managedImage(ctx, i)

	if err != nil {
		return observation{report: r}, err
	}

	container, err := s.Engine.Container(ctx, i)

	if err != nil {
		return observation{report: r}, err
	}

	if container.ID != "" {
		if container.Labels[OwnerLabel] != i.ContainerName || container.Labels[ConfigLabel] != i.Configuration() || !container.Configuration {
			return observation{report: r}, fmt.Errorf("container/configuration collision: %s is not this matching owned instance; leave it unchanged", i.ContainerName)
		}

		r.ContainerID = container.ID
		r.ImageID = container.ImageID
	}

	volume, exists, err := s.Engine.Volume(ctx, i)

	if err != nil {
		return observation{report: r}, err
	}

	if exists && volume[OwnerLabel] != i.ContainerName {
		return observation{report: r}, fmt.Errorf("volume collision: %s is not owned by %s; leave it unchanged", i.DataVolume, i.ContainerName)
	}

	return observation{report: r, image: image, container: container, volumeExists: exists}, nil
}

func (s RegistryComponentApplication) Status(ctx context.Context, i Instance) (Report, error) {
	observed, err := s.observe(ctx, i)
	r := observed.report

	if err != nil {
		return r, err
	}

	r.State = "absent"

	if observed.container.ID != "" {
		r.State = "stopped"

		if observed.container.Running {
			r.State = "running-unready"

			if s.Readiness.Ready(ctx, i.Endpoint()) {
				r.State = "ready"
			}
		}
	}

	return r, nil
}

func (s RegistryComponentApplication) Stop(ctx context.Context, i Instance) (Report, error) {
	observed, err := s.observe(ctx, i)
	r := observed.report

	if err != nil {
		return r, err
	}

	if observed.container.Running {
		if err := s.Engine.Stop(ctx, observed.container.ID); err != nil {
			return r, err
		}
	}

	r.State = "stopped"
	return r, nil
}

func (s RegistryComponentApplication) Start(ctx context.Context, i Instance) (Report, error) {
	observed, err := s.observe(ctx, i)
	r := observed.report

	if err != nil {
		return r, err
	}

	image := observed.image
	container := observed.container

	if container.Running {
		if container.ImageID != image.ID {
			return r, fmt.Errorf("managed image mismatch: running %s, managed %s; explicitly stop/start to adopt it", container.ImageID, image.ID)
		}
	} else {
		if image.ID == "" {
			if err := s.Engine.Build(ctx, i); err != nil {
				return r, err
			}

			image, err = s.Engine.Image(ctx, i)

			if err != nil {
				return r, err
			}

			r.ManagedID = image.ID
		}

		if !observed.volumeExists {
			if err := s.Engine.CreateVolume(ctx, i); err != nil {
				return r, err
			}

			created, present, err := s.Engine.Volume(ctx, i)

			if err != nil {
				return r, err
			}

			if !present || created[OwnerLabel] != i.ContainerName {
				return r, fmt.Errorf("volume collision: %s appeared without matching ownership; leave it unchanged", i.DataVolume)
			}
		}

		if container.ID != "" && container.ImageID != image.ID {
			if err := s.Engine.Remove(ctx, container.ID); err != nil {
				return r, err
			}

			container.ID = ""
		}

		if container.ID == "" {
			if err := s.Engine.Create(ctx, i, image.ID); err != nil {
				return r, err
			}

			container, err = s.Engine.Container(ctx, i)

			if err != nil {
				return r, err
			}
		}

		if err := s.Engine.Start(ctx, container.ID); err != nil {
			return r, fmt.Errorf("start registry (check loopback port %d availability): %w", i.Port, err)
		}
	}

	wait, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	if err := s.Readiness.Wait(wait, i.Endpoint()); err != nil {
		return r, fmt.Errorf("registry %s running-unready at %s; inspect its Podman logs: %w", i.ContainerName, i.Endpoint(), err)
	}

	r.ContainerID = container.ID
	r.ImageID = container.ImageID
	r.State = "ready"
	return r, nil
}
