package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	"github.com/jonathan-tyler/devcorator/components/profiles"
	"github.com/jonathan-tyler/devcorator/components/registry"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) > 0 {
		switch args[0] {
		case "up":
			return up(args[1:], stdout, stderr)
		case "registry":
			return runRegistry(args[1:], stdout, stderr)
		}
	}

	if len(args) > 1 || (len(args) == 1 && args[0] != "-h" && args[0] != "--help") {
		fmt.Fprintf(stderr, "devcorator: unsupported arguments %q\nUse devcorator --help for usage.\n", args)
		return 2
	}

	_, err := io.WriteString(stdout, "Devcorator — Development environment decoration.\n\nUsage: devcorator [-h | --help]\n       devcorator up --workspace-folder DIR --profile DIR\n       devcorator registry <build|start|stop|status> [options]\n\nNative up applies one Feature profile using installed Dev Container CLI and rootless Podman.\nRegistry management uses rootless Podman independently of the Dev Container CLI.\nThe distroless image provides help information only; external execution tools are not bundled.\n\nOptions:\n  -h, --help  Show this help.\n")

	if err != nil {
		fmt.Fprintf(stderr, "devcorator: write help: %v\n", err)
		return 1
	}

	return 0
}

func up(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("up", flag.ContinueOnError)
	flags.SetOutput(stderr)

	var request profiles.ProfilesApplyRequest

	flags.StringVar(&request.WorkspaceFolder, "workspace-folder", "", "Project workspace directory (required)")
	flags.StringVar(&request.ProfileFolder, "profile", "", "Native Feature profile directory (required)")

	err := flags.Parse(args)

	if err == flag.ErrHelp {
		return 0
	}

	if err != nil || flags.NArg() != 0 || request.WorkspaceFolder == "" || request.ProfileFolder == "" {
		fmt.Fprintln(stderr, "devcorator: up requires --workspace-folder DIR and --profile DIR; no positional arguments")
		return 2
	}

	configured, err := configuredAuthSecret()

	if err != nil {
		fmt.Fprintf(stderr, "devcorator: %v\n", err)
		return 1
	}

	request.AuthSecret = configured
	component := profiles.CreateNativeProfilesComponent(stderr)
	environment, err := component.Apply(context.Background(), request)

	if err != nil {
		fmt.Fprintf(stderr, "devcorator: %v\n", err)
		return 1
	}

	if err := json.NewEncoder(stdout).Encode(environment); err != nil {
		fmt.Fprintf(stderr, "devcorator: write environment identity: %v\n", err)
		return 1
	}

	return 0
}

func runRegistry(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] == "--help" || args[0] == "-h" {
		if len(args) > 1 {
			fmt.Fprintln(stderr, "devcorator: registry help does not accept extra arguments")
			return 2
		}

		fmt.Fprintln(stdout, "Usage: devcorator registry <build|start|stop|status> [--port 5000] [--container-name devcorator-registry] [--data-volume devcorator-registry-data]\nRootless Podman only; unauthenticated HTTP on loopback. Stop retains published data.")
		return 0
	}

	action := args[0]

	if action != "build" && action != "start" && action != "stop" && action != "status" {
		fmt.Fprintf(stderr, "devcorator: unsupported registry action %q\n", action)
		return 2
	}

	flags := flag.NewFlagSet("registry "+action, flag.ContinueOnError)
	flags.SetOutput(stderr)

	i := registry.Instance{}
	flags.IntVar(&i.Port, "port", 5000, "Loopback HTTP port")
	flags.StringVar(&i.ContainerName, "container-name", "devcorator-registry", "Selected container name")
	flags.StringVar(&i.DataVolume, "data-volume", "devcorator-registry-data", "Persistent named volume")

	err := flags.Parse(args[1:])

	if err == flag.ErrHelp {
		return 0
	}

	if err != nil {
		return 2
	}

	if flags.NArg() != 0 {
		fmt.Fprintln(stderr, "devcorator: registry commands do not accept positional arguments")
		return 2
	}

	if err := i.Validate(); err != nil {
		fmt.Fprintf(stderr, "devcorator: %v\n", err)
		return 2
	}

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	component := registry.RegistryComponent{}
	var report registry.Report

	switch action {
	case "build":
		report, err = component.Build(ctx, i)
	case "start":
		report, err = component.Start(ctx, i)
	case "stop":
		report, err = component.Stop(ctx, i)
	case "status":
		report, err = component.Status(ctx, i)
	}

	if err != nil {
		fmt.Fprintf(stderr, "devcorator: %v\n", err)
		return 1
	}

	_, err = fmt.Fprintf(stdout, "%s endpoint=%s container=%s container-id=%s image=%s image-id=%s managed-image-id=%s volume=%s\n", report.State, i.Endpoint(), i.ContainerName, report.ContainerID, i.Image(), report.ImageID, report.ManagedID, i.DataVolume)

	if err != nil {
		fmt.Fprintf(stderr, "devcorator: write registry result: %v\n", err)
		return 1
	}

	if report.State == "running-unready" {
		return 1
	}

	return 0
}
