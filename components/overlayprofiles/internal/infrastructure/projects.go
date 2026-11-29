package infrastructure

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/jonathan-tyler/devcorator/components/overlayprofiles/internal/core"
)

var _ core.ProjectSources = NativeEnvironment{}

func projectDirectory(path string) (string, error) {
	absolute, err := filepath.Abs(path)

	if err != nil {
		return "", err
	}

	info, err := os.Lstat(absolute)

	if err != nil {
		return "", err
	}

	if !info.IsDir() {
		return "", fmt.Errorf("workspace search root must be a directory, not a symlink: %s", absolute)
	}

	return absolute, nil
}

func (native NativeEnvironment) ResolveProject(config, workspace string) (core.Project, error) {
	absolute, err := filepath.Abs(config)

	if err != nil {
		return core.Project{}, err
	}

	if workspace == "" {
		workspace = core.ProjectWorkspace(absolute)
	}

	if workspace == "" {
		return core.Project{}, fmt.Errorf("nonstandard config %s requires --workspace-folder", absolute)
	}

	workspace, err = projectDirectory(workspace)

	if err != nil {
		return core.Project{}, err
	}

	info, err := os.Stat(absolute)

	if err != nil {
		return core.Project{}, err
	}

	if !info.Mode().IsRegular() {
		return core.Project{}, fmt.Errorf("project config must be a regular file: %s", absolute)
	}

	object, err := readObject(absolute)

	if err != nil {
		return core.Project{}, err
	}

	name, err := core.ProjectName(object)

	if err != nil {
		return core.Project{}, fmt.Errorf("project %s: %w", absolute, err)
	}

	if name == "" {
		name = filepath.Base(workspace)
	}

	return core.Project{Config: absolute, Workspace: workspace, Name: name}, nil
}

func (native NativeEnvironment) DiscoverProjects(root string) ([]core.Project, []error, error) {
	root, err := projectDirectory(root)

	if err != nil {
		return nil, nil, err
	}

	var projects []core.Project
	var issues []error
	err = filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkError error) error {
		if walkError != nil {
			issues = append(issues, fmt.Errorf("discover %s: %w", path, walkError))
			return nil
		}

		if entry.IsDir() {
			if entry.Name() == ".git" {
				return filepath.SkipDir
			}

			return nil
		}

		// WalkDir never follows directory symlinks. Do not read config symlinks either.
		if !entry.Type().IsRegular() || core.ProjectWorkspace(path) == "" {
			return nil
		}

		project, err := native.ResolveProject(path, "")

		if err != nil {
			issues = append(issues, err)
			return nil
		}

		projects = append(projects, project)
		return nil
	})

	return projects, issues, err
}
