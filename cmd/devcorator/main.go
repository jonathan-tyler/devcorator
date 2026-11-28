package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jonathan-tyler/devcorator/components/registry"
)

func main() {
	code := run(os.Args[1:], os.Stdout, os.Stderr)

	if code < 0 {
		received := syscall.Signal(-code)
		signal.Reset(received)
		_ = syscall.Kill(os.Getpid(), received)
		time.Sleep(time.Second)
		code = 128 + int(received)
	}

	os.Exit(code)
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) > 0 {
		switch args[0] {
		case "registry":
			return runRegistry(args[1:], stdout, stderr)
		case "list", "stop", "down", "exec":
			return runLifecycle(args, stdout, stderr)
		}
	}

	if len(args) > 0 && args[0] != "-h" && args[0] != "--help" {
		return forward(args, stdout, stderr)
	}

	if len(args) > 1 || (len(args) == 1 && args[0] != "-h" && args[0] != "--help") {
		fmt.Fprintf(stderr, "devcorator: unsupported arguments %q\nUse devcorator --help for usage.\n", args)
		return 2
	}

	_, err := io.WriteString(stdout, "Devcorator — Development environment decoration.\n\nUsage: devcorator <devcontainer command> [native options]\n       devcorator <up|build|read-configuration> [--pick] [--overlay DIR] [native options]\n       devcorator list [--workspace-folder DIR] [--all] [--json]\n       devcorator <stop|down|exec> [--pick] [--workspace-folder DIR] [--config FILE] [--container-id ID] [options]\n       devcorator registry <build|start|stop|status> [options]\n\nOrdinary calls use native configuration lookup without selection UI.\n--pick assists unresolved configuration, overlay profile or existing-container choices using stdin/stderr terminals.\n--overlay DIR applies an overlay profile with native Features and optional mounts; explicit selectors bypass their respective choices.\nForwards the installed supported Dev Container CLI command surface without a shell.\nWorkspace lifecycle selects inspected instances; exec forwards using the selected exact ID.\nAmbiguous lifecycle calls require --pick or explicit selectors such as --container-id for scripts.\nDefaults: Podman and podman-compose; explicit native executable paths override settings.\nRegistry management and direct workspace management use rootless Podman independently of the Dev Container CLI.\nHelp requires no tools or configuration. External execution tools are not bundled.\n\nOptions:\n  -h, --help  Show wrapper help.\n")

	if err != nil {
		fmt.Fprintf(stderr, "devcorator: write help: %v\n", err)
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
