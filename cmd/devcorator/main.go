package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/jonathan-tyler/devcorator/components/application"
	"github.com/jonathan-tyler/devcorator/components/profiles"
)

func main() {
	component := application.ApplicationComponent{}
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr, component))
}

func run(args []string, stdout, stderr io.Writer, component application.ApplicationComponent) int {
	if len(args) > 0 && args[0] == "up" {
		return up(args[1:], stdout, stderr)
	}

	if len(args) > 1 || (len(args) == 1 && args[0] != "-h" && args[0] != "--help") {
		fmt.Fprintf(stderr, "devcorator: unsupported arguments %q\nUse devcorator --help for usage.\n", args)
		return 2
	}

	description := component.Describe()
	_, err := fmt.Fprintf(stdout, "%s — %s\n\nUsage: devcorator [-h | --help]\n       devcorator up --workspace-folder DIR --profile DIR [--auth-secret NAME]\n\nNative up applies one Feature profile using installed Dev Container CLI and rootless Podman.\nThe distroless image provides help information only; external execution tools are not bundled.\n\nOptions:\n  -h, --help  Show this help.\n", description.Name, description.Purpose)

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
	flags.StringVar(&request.AuthSecret, "auth-secret", "", "Existing Podman secret name; runtime read-only OpenCode auth binding")
	err := flags.Parse(args)

	if err == flag.ErrHelp {
		return 0
	}

	if err != nil || flags.NArg() != 0 || request.WorkspaceFolder == "" || request.ProfileFolder == "" {
		fmt.Fprintln(stderr, "devcorator: up requires --workspace-folder DIR and --profile DIR; no positional arguments")
		return 2
	}

	component := profiles.CreateLocalProfilesComponent(stderr)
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
