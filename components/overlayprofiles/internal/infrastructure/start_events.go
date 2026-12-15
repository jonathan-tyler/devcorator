package infrastructure

import (
	"context"
	_ "embed"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"time"
)

//go:embed start-events-provider.sh
var startEventsProvider []byte

func (native NativeEnvironment) up(ctx context.Context, replay bool, args []string) ([]byte, error) {
	if !replay {
		return native.command(ctx, "devcontainer", args...)
	}

	// Each enabled route inserts its own provider before any caller arguments.
	providerOption := slices.Index(args, "--docker-path")

	if providerOption < 0 || providerOption+1 >= len(args) {
		return nil, fmt.Errorf("cannot replay Podman start events without a startup provider")
	}

	directory, err := os.MkdirTemp("", "devcorator-start-events-")

	if err != nil {
		return nil, fmt.Errorf("create Podman start-event adapter: %w", err)
	}

	defer os.RemoveAll(directory)

	adapter := filepath.Join(directory, "podman-start-events")

	if err := os.WriteFile(adapter, startEventsProvider, 0700); err != nil {
		return nil, fmt.Errorf("write Podman start-event adapter: %w", err)
	}

	forwarded := slices.Clone(args)
	forwarded[providerOption+1] = adapter

	// Anchor the replay before native startup can launch either side of the race.
	native.replayEngine = args[providerOption+1]
	native.replaySince = time.Now().UTC().Format(time.RFC3339Nano)

	return native.command(ctx, "devcontainer", forwarded...)
}
