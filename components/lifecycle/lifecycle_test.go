package lifecycle_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jonathan-tyler/devcorator/components/lifecycle"
)

func TestMain(tests *testing.M) {
	if os.Getenv("LIFECYCLE_COMPONENT_ENDPOINT") == "1" {
		switch os.Args[1] {
		case "ps":
			fmt.Println("exact-id")
		case "inspect":
			fmt.Println(`[{"Id":"exact-id","Name":"/example","State":{"Status":"running"},"Config":{"Labels":{"devcontainer.local_folder":"/workspace","devcontainer.config_file":"/workspace/config.json"}}}]`)
		case "stop", "rm":
			_ = os.WriteFile(os.Getenv("LIFECYCLE_EFFECT"), []byte(strings.Join(os.Args[1:], "|")), 0600)
		default:
			os.Exit(1)
		}

		os.Exit(0)
	}

	os.Exit(tests.Run())
}

func TestPublicLifecycleIdentitySelectionAndRevalidation(t *testing.T) {
	endpoint, err := os.Executable()

	if err != nil {
		t.Fatal(err)
	}

	effect := filepath.Join(t.TempDir(), "effect")
	t.Setenv("LIFECYCLE_COMPONENT_ENDPOINT", "1")
	t.Setenv("LIFECYCLE_EFFECT", effect)
	component := lifecycle.CreateRuntimeLifecycleComponent(endpoint, io.Discard)
	ctx := context.Background()
	targets, err := component.List(ctx, "/workspace", false)

	if err != nil {
		t.Fatal(err)
	}

	data, err := json.Marshal(targets)

	if err != nil || string(data) != `[{"id":"exact-id","name":"example","state":"running","workspaceFolder":"/workspace","configFile":"/workspace/config.json"}]` {
		t.Fatalf("inventory: %s %v", data, err)
	}

	selectors := lifecycle.LifecycleSelectors{ContainerID: "exact-id", WorkspaceFolder: "/workspace", ConfigFile: "/workspace/config.json"}
	candidates, err := component.Candidates(ctx, selectors, "stop")

	if err != nil || len(candidates) != 1 {
		t.Fatalf("selection: %v %v", candidates, err)
	}

	changed := candidates[0]
	changed.WorkspaceFolder = "/changed"

	if _, err := component.Act(ctx, selectors, "stop", changed); err == nil {
		t.Fatal("changed selection was accepted")
	}

	if _, err := os.Stat(effect); !os.IsNotExist(err) {
		t.Fatal("rejected target caused effects")
	}

	unchanged, err := component.Act(ctx, selectors, "stop", candidates[0])

	if err != nil || unchanged {
		t.Fatalf("stop: unchanged=%v %v", unchanged, err)
	}

	if data, err := os.ReadFile(effect); err != nil || string(data) != "stop|exact-id" {
		t.Fatalf("wrong exact-ID effect: %q %v", data, err)
	}
}
