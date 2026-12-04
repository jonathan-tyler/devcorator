package assembledagent_test

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

type imageLayers struct {
	RootFS  struct{ Layers []string }
	History []struct {
		Command string `json:"created_by"`
		Empty   bool   `json:"empty_layer"`
	}
}

type featureLayers struct {
	throughTools    []string
	tools, dotfiles string
}

// OCI filesystem diff IDs follow only the nonempty history entries. Named contexts
// and the plain Feature transport need not have the same number of setup layers.
func (image imageLayers) installedFeatures() (featureLayers, error) {
	var layers featureLayers
	index := 0

	for _, entry := range image.History {
		if entry.Empty {
			continue
		}

		if index == len(image.RootFS.Layers) {
			return featureLayers{}, fmt.Errorf("image history has more filesystem steps than diff IDs")
		}

		if strings.Contains(entry.Command, "./devcontainer-features-install.sh") {
			switch {
			case strings.Contains(entry.Command, "cd /tmp/dev-container-features/tools-agent_"):
				if layers.tools != "" || layers.dotfiles != "" {
					return featureLayers{}, fmt.Errorf("expected a single tools installation before dotfiles")
				}

				layers.tools = image.RootFS.Layers[index]
				layers.throughTools = image.RootFS.Layers[:index+1]
			case strings.Contains(entry.Command, "cd /tmp/dev-container-features/dotfiles-agent_"):
				if layers.tools == "" || layers.dotfiles != "" {
					return featureLayers{}, fmt.Errorf("expected a single dotfiles installation after tools")
				}

				layers.dotfiles = image.RootFS.Layers[index]
			}
		}

		index++
	}

	if index != len(image.RootFS.Layers) || layers.tools == "" || layers.dotfiles == "" {
		return featureLayers{}, fmt.Errorf("image history does not map to diff IDs and both Feature installations")
	}

	return layers, nil
}

func TestFeatureInstallLayersIgnoreMetadataAndSetupSteps(t *testing.T) {
	fixture := []byte(`{
		"RootFS": {"Layers": ["base", "tools-setup", "tools-diff", "dotfiles-setup", "dotfiles-diff"]},
		"History": [
			{"created_by":"base"},
			{"created_by":"USER root", "empty_layer":true},
			{"created_by":"COPY tools"},
			{"created_by":"cd /tmp/dev-container-features/tools-agent_0 && ./devcontainer-features-install.sh"},
			{"created_by":"COPY dotfiles"},
			{"created_by":"cd /tmp/dev-container-features/dotfiles-agent_1 && ./devcontainer-features-install.sh"},
			{"created_by":"LABEL metadata", "empty_layer":true}
		]
	}`)

	var image imageLayers

	if err := json.Unmarshal(fixture, &image); err != nil {
		t.Fatal(err)
	}

	layers, err := image.installedFeatures()

	if err != nil {
		t.Fatal(err)
	}

	want := featureLayers{throughTools: []string{"base", "tools-setup", "tools-diff"}, tools: "tools-diff", dotfiles: "dotfiles-diff"}

	if !reflect.DeepEqual(layers, want) {
		t.Fatalf("got %+v; want %+v", layers, want)
	}
}
