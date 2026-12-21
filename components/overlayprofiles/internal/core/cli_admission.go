package core

import (
	"context"
	_ "embed"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
	"time"
)

//go:embed devcontainer-cli-version.txt
var supportedCLI string

func SupportedDevContainerCLI() string {
	return strings.TrimSpace(supportedCLI)
}

type InstalledCLI interface {
	Version(context.Context) (string, error)
}

var cliVersionOutput = regexp.MustCompile(`^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-[0-9A-Za-z-]+(\.[0-9A-Za-z-]+)*)?(\+[0-9A-Za-z-]+(\.[0-9A-Za-z-]+)*)?$`)

// AdmitCLI checks that the installed tool answers its version probe before delegation.
func AdmitCLI(ctx context.Context, cli InstalledCLI, diagnostics io.Writer) error {
	observed, err := cli.Version(ctx)
	tested := SupportedDevContainerCLI()

	if err == nil && !cliVersionOutput.MatchString(observed) {
		err = fmt.Errorf("unrecognized version output")
	}

	if err != nil {
		// A failed version probe is a wrapper error, not a delegated command exit.
		return fmt.Errorf("Dev Container CLI admission: required a usable CLI (tested @devcontainers/cli %s); observed %q (%v). Install @devcontainers/cli@%s in your tool environment and ensure that devcontainer is executable on PATH; verify with devcontainer --version", tested, observed, err, tested)
	}

	if observed == tested {
		return ctx.Err()
	}

	if diagnostics == nil {
		diagnostics = os.Stderr
	}

	fmt.Fprintf(diagnostics, "Warning: installed Dev Container CLI %s is not the tested version %s; execution will continue in 3 seconds on a best-effort basis.\n", observed, tested)

	pause := time.NewTimer(3 * time.Second)
	defer pause.Stop()

	select {
	case <-pause.C:
		return ctx.Err()
	case <-ctx.Done():
		return ctx.Err()
	}
}
