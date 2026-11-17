package core

import (
	"encoding/json"
	"fmt"
	"path/filepath"
)

// Project keeps the source definition associated with its local workspace, not its container path.
type Project struct {
	Config    string
	Workspace string
	Name      string
}

// ProjectSources performs read-only discovery and explicit source resolution.
type ProjectSources interface {
	DiscoverProjects(string) ([]Project, []error, error)
	ResolveProject(string, string) (Project, error)
}

// ProjectWorkspace recognizes only layouts with an unambiguous local project root.
func ProjectWorkspace(config string) string {
	directory := filepath.Dir(config)

	if filepath.Base(config) == ".devcontainer.json" {
		return directory
	}

	if filepath.Base(config) != "devcontainer.json" {
		return ""
	}

	if filepath.Base(directory) == ".devcontainer" {
		return filepath.Dir(directory)
	}

	parent := filepath.Dir(directory)

	if filepath.Base(parent) == ".devcontainer" {
		return filepath.Dir(parent)
	}

	return ""
}

// ProjectName admits native single-container definitions without applying the profile allowlist.
func ProjectName(object map[string]json.RawMessage) (string, error) {
	var name string

	if raw, present := object["name"]; present {
		if json.Unmarshal(raw, &name) != nil || string(raw) == "null" {
			return "", fmt.Errorf("project name must be a string")
		}
	}

	if _, compose := object["dockerComposeFile"]; compose {
		return "", fmt.Errorf("project selection supports single-container image/build definitions, not Compose")
	}

	var image, dockerfile string
	var build map[string]json.RawMessage
	_ = json.Unmarshal(object["image"], &image)
	_ = json.Unmarshal(object["dockerFile"], &dockerfile)
	_ = json.Unmarshal(object["build"], &build)

	if image == "" && dockerfile == "" && build == nil {
		return "", fmt.Errorf("project requires a native image or build definition")
	}

	return name, nil
}
