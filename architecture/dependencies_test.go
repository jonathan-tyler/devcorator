package architecture_test

import (
	"encoding/json"
	"io"
	"os/exec"
	"slices"
	"strings"
	"testing"
)

const module = "github.com/jonathan-tyler/devcorator/"

func TestComponentDependencies(t *testing.T) {
	command := exec.Command("go", "list", "-deps", "-json", "../...")
	output, err := command.Output()

	if err != nil {
		t.Fatal(err)
	}

	graph := map[string][]string{}
	decoder := json.NewDecoder(strings.NewReader(string(output)))

	for {
		var item struct {
			ImportPath string
			Imports    []string
		}

		err := decoder.Decode(&item)

		if err == io.EOF {
			break
		}

		if err != nil {
			t.Fatal(err)
		}

		graph[item.ImportPath] = item.Imports
	}

	for _, violation := range violations(graph) {
		t.Error(violation)
	}
}

// Go enforces internal visibility and package cycles, but not these transitive directions.
func violations(graph map[string][]string) []string {
	var result []string
	components := map[string]map[string]bool{}

	for source := range graph {
		if strings.HasPrefix(source, module) &&
			!strings.HasPrefix(source, module+"components/") &&
			!strings.HasPrefix(source, module+"cmd/") &&
			source != module+"architecture" && source != module+"registry" &&
			source != module+"internal/jsonc" &&
			!strings.HasPrefix(source, module+"tests/") {
			result = append(result, "unsupported global package: "+source)
		}

		if !strings.HasPrefix(source, module+"components/") {
			continue
		}

		seen := map[string]bool{}
		var visit func(string)
		visit = func(target string) {
			if seen[target] {
				return
			}

			seen[target] = true
			owner := componentOwner(source)
			dependencyOwner := componentOwner(target)

			if dependencyOwner != "" && owner != dependencyOwner {
				if components[owner] == nil {
					components[owner] = map[string]bool{}
				}

				components[owner][dependencyOwner] = true
			}

			isDriver := strings.HasPrefix(target, module+"cmd/")
			coreToInfrastructure := strings.Contains(source, "/internal/core") && strings.Contains(target, "/internal/infrastructure")
			registryOverlayProfile := (owner == "registry" && dependencyOwner == "overlayprofiles") || (owner == "overlayprofiles" && dependencyOwner == "registry")
			reverseLifecycle := (owner == "overlayprofiles" || owner == "registry") && dependencyOwner == "lifecycle"
			siblingInternals := owner != dependencyOwner && dependencyOwner != "" && strings.Contains(target, "/internal/") && slices.Contains(graph[source], target)
			sharedKernel := dependencyOwner == "shared" || dependencyOwner == "kernel"
			presentationSDK := strings.HasPrefix(target, "github.com/manifoldco/promptui") || strings.HasPrefix(target, "github.com/chzyer/readline") || strings.HasPrefix(target, "github.com/creack/pty")

			if isDriver || coreToInfrastructure || registryOverlayProfile || reverseLifecycle || siblingInternals || sharedKernel || presentationSDK {
				result = append(result, source+" must not depend on "+target)
			}

			for _, dependency := range graph[target] {
				visit(dependency)
			}
		}

		for _, dependency := range graph[source] {
			visit(dependency)
		}
	}

	active := map[string]bool{}
	finished := map[string]bool{}
	var visitComponent func(string)
	visitComponent = func(component string) {
		if active[component] {
			result = append(result, "component dependency cycle at "+component)
			return
		}

		if finished[component] {
			return
		}

		active[component] = true

		for dependency := range components[component] {
			visitComponent(dependency)
		}

		active[component] = false
		finished[component] = true
	}

	for component := range components {
		visitComponent(component)
	}

	return result
}

func componentOwner(path string) string {
	name, found := strings.CutPrefix(path, module+"components/")

	if !found {
		return ""
	}

	owner, _, _ := strings.Cut(name, "/")
	return owner
}

func TestDependencyPolicy(t *testing.T) {
	component := module + "components/overlayprofiles"
	core := component + "/internal/core"
	infrastructure := component + "/internal/infrastructure"
	driver := module + "cmd/devcorator"

	for _, scenario := range []struct {
		name  string
		graph map[string][]string
		valid bool
	}{
		{"explicit composition", map[string][]string{driver: {component}, component: {core, infrastructure}, infrastructure: {core}}, true},
		{"core cannot use infrastructure", map[string][]string{core: {infrastructure}}, false},
		{"core cannot reach infrastructure indirectly", map[string][]string{core: {"bridge"}, "bridge": {infrastructure}}, false},
		{"component cannot use driver", map[string][]string{component: {driver}}, false},
		{"component cannot reach driver indirectly", map[string][]string{core: {"bridge"}, "bridge": {driver}}, false},
		{"sibling root consumption", map[string][]string{component: {module + "components/settings"}}, true},
		{"collapsed component cycle", map[string][]string{
			component:                      {module + "components/settings"},
			module + "components/settings": {core},
		}, false},
		{"registry composition", map[string][]string{
			driver:                         {module + "components/registry"},
			module + "components/registry": {module + "components/registry/internal/core", module + "components/registry/internal/infrastructure"},
			module + "components/registry/internal/infrastructure": {module + "components/registry/internal/core", module + "registry"},
		}, true},
		{"registry core cannot use adapter", map[string][]string{module + "components/registry/internal/core": {module + "components/registry/internal/infrastructure"}}, false},
		{"registry cannot use overlay profiles", map[string][]string{module + "components/registry": {component}}, false},
		{"overlay profiles cannot use registry", map[string][]string{component: {module + "components/registry"}}, false},
		{"no shared kernel", map[string][]string{component: {module + "components/shared"}}, false},
		{"picker SDK stays in commands", map[string][]string{component: {"github.com/manifoldco/promptui"}}, false},
		{"lifecycle composition", map[string][]string{driver: {module + "components/lifecycle"}, module + "components/lifecycle": {module + "components/lifecycle/internal/core", module + "components/lifecycle/internal/infrastructure"}, module + "components/lifecycle/internal/infrastructure": {module + "components/lifecycle/internal/core"}}, true},
		{"overlay profiles cannot import lifecycle", map[string][]string{component: {module + "components/lifecycle"}}, false},
		{"lifecycle cannot use sibling internals", map[string][]string{module + "components/lifecycle": {core}}, false},
		{"lifecycle cannot use picker SDK", map[string][]string{module + "components/lifecycle": {"github.com/manifoldco/promptui"}}, false},
		{"no global workflow helper", map[string][]string{component: {module + "workflow"}, module + "workflow": {}}, false},
		{"shared JSONC syntax", map[string][]string{core: {module + "internal/jsonc"}, module + "internal/jsonc": {"encoding/json"}}, true},
		{"no arbitrary internal helper", map[string][]string{component: {module + "internal/workflow"}, module + "internal/workflow": {}}, false},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			found := violations(scenario.graph)

			if (len(found) == 0) != scenario.valid {
				t.Fatalf("valid=%v, violations=%v", scenario.valid, found)
			}
		})
	}
}
