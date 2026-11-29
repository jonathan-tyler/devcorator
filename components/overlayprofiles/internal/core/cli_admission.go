package core

import (
	"context"
	_ "embed"
	"fmt"
	"strings"
)

//go:embed devcontainer-cli-version.txt
var supportedCLI string

func SupportedDevContainerCLI() string {
	return strings.TrimSpace(supportedCLI)
}

type InstalledCLI interface {
	Version(context.Context) (string, error)
}

func admitCLI(ctx context.Context, cli InstalledCLI) error {
	observed, err := cli.Version(ctx)
	required := SupportedDevContainerCLI()
	reason := "not the exact supported version"

	if err == nil && observed == required {
		return nil
	}

	if err != nil {
		reason = err.Error()
	}

	return fmt.Errorf("Dev Container CLI admission: required @devcontainers/cli %s; observed %q (%s). Install @devcontainers/cli@%s in your tool environment and ensure that devcontainer is executable on PATH; verify with devcontainer --version", required, observed, reason, required)
}
