package main

import (
	"fmt"
	"io"
	"os"

	"github.com/jonathan-tyler/devcorator/components/application"
)

func main() {
	component := application.ApplicationComponent{}
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr, component))
}

func run(args []string, stdout, stderr io.Writer, component application.ApplicationComponent) int {
	if len(args) > 1 || (len(args) == 1 && args[0] != "-h" && args[0] != "--help") {
		fmt.Fprintf(stderr, "devcorator: unsupported arguments %q\nUse devcorator --help for usage.\n", args)
		return 2
	}

	description := component.Describe()
	_, err := fmt.Fprintf(stdout, "%s — %s\n\nUsage: devcorator [-h | --help]\n\n%s\n\nOptions:\n  -h, --help  Show this help.\n", description.Name, description.Purpose, description.Capability)

	if err != nil {
		fmt.Fprintf(stderr, "devcorator: write help: %v\n", err)
		return 1
	}

	return 0
}
