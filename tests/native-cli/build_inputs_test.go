package nativecli_test

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/jonathan-tyler/devcorator/tests/internal/labtest"
)

const (
	excludedInput = "synthetic excluded build bytes\n"
	outsideInput  = "synthetic parent-only build bytes\n"
)

type buildInputsCase struct {
	name, context, copyLine, containerIgnore, dockerIgnore string
	wantFailure, legacy                                    bool
}

func TestBuildInputBoundaries(t *testing.T) {
	l := labtest.Open(t, filepath.Join(os.Getenv("FEATURE_OUTPUT"), "build-inputs"), os.Getenv("FEATURE_OWNER"))

	labtest.Must(t, os.Mkdir(l.Dir, 0700))
	l.ProtectRepository()

	native, err := exec.LookPath("devcontainer")

	labtest.Must(t, err)

	engine, err := exec.LookPath("podman")

	labtest.Must(t, err)

	pin, err := os.ReadFile(filepath.Join(l.Repo, "components/overlayprofiles/internal/core/devcontainer-cli-version.txt"))

	labtest.Must(t, err)
	l.Equal(strings.TrimSpace(l.Run("cli-version", native, "--version")), strings.TrimSpace(string(pin)))
	l.Equal(strings.TrimSpace(l.Run("rootless", engine, "info", "--format", "{{.Host.Security.Rootless}} {{.Host.Arch}}")), "true amd64")
	l.Run("engine-version", engine, "version")
	l.Run("base-image", engine, "image", "inspect", "--format", "{{.Id}} {{.Os}}/{{.Architecture}}", labtest.Base)

	binary := l.Binary("")
	observer, err := os.ReadFile(filepath.Join(l.Repo, "tests/native-cli/fixture/observe-build-inputs.sh"))

	labtest.Must(t, err)
	l.Write("bin/devcontainer", observer, 0700)
	l.Write("bin/podman", observer, 0700)
	l.Write("forbidden-markers", []byte(excludedInput+outsideInput), 0600)
	l.Write("registry-auth.json", []byte("{}\n"), 0600)
	l.Setenv("PATH", l.Path("bin")+":"+os.Getenv("PATH"))
	l.Setenv("BASH_ENV", "")
	l.Setenv("BOUNDARY_NATIVE", native)
	l.Setenv("BOUNDARY_ENGINE", engine)
	l.Setenv("BOUNDARY_MARKERS", l.Path("forbidden-markers"))
	l.Setenv("DEVCORATOR_DOCKER_PATH", l.Path("bin/podman"))
	l.Setenv("DEVCORATOR_DOCKER_COMPOSE_PATH", "/usr/bin/false")
	l.Setenv("XDG_CONFIG_HOME", l.Path("settings"))
	l.Setenv("DOCKER_CONFIG", l.Path("docker"))
	l.Setenv("REGISTRY_AUTH_FILE", l.Path("registry-auth.json"))
	l.Setenv("GIT_OPTIONAL_LOCKS", "0")

	for _, scenario := range []buildInputsCase{
		{name: "containerignore-precedence", context: "../..", copyLine: "COPY . /build-proof/", containerIgnore: ".git\nexcluded\n", dockerIgnore: ".git\nshared\n"},
		{name: "dockerignore-fallback", context: "../..", copyLine: "COPY . /build-proof/", dockerIgnore: ".git\nexcluded\n"},
		{name: "child-context", context: "..", copyLine: "COPY ../parent-only /build-proof/parent-only", wantFailure: true},
		{name: "legacy-feature-content", context: "../..", copyLine: "COPY . /build-proof/", containerIgnore: ".git\nexcluded\n", legacy: true},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			nativeCode := runBuildInputsCase(l.With(t), scenario, native, engine, false)
			wrappedCode := runBuildInputsCase(l.With(t), scenario, binary, engine, true)

			l.With(t).Equal(wrappedCode, nativeCode)
		})
	}
}

func runBuildInputsCase(parent *labtest.Lab, scenario buildInputsCase, program, engine string, wrapped bool) int {
	l := parent.With(parent.T)
	mode := "native"

	if wrapped {
		mode = "wrapped"
	}

	l.Dir = parent.Path(scenario.name + "-" + mode)

	for _, name := range []string{"tmp", "trace"} {
		labtest.Must(l.T, os.MkdirAll(l.Path(name), 0700))
	}

	l.Setenv("TMPDIR", l.Path("tmp"))
	l.Setenv("BOUNDARY_TRACE", l.Path("trace"))

	workspace := l.Path("source/project/child")
	config := filepath.Join(workspace, ".devcontainer/devcontainer.json")
	profile := l.Path("source/profile")
	targetName := l.Owner + "-" + scenario.name + "-" + mode
	selector := []string{"-aq", "--no-trunc", "--filter", "label=devcorator.build-inputs=" + targetName}

	l.Equal(strings.TrimSpace(l.Run("initial-name", engine, "ps", "-aq", "--filter", "name=^"+regexp.QuoteMeta(targetName)+"$")), "")
	l.Equal(strings.TrimSpace(l.Run("initial-label", engine, append([]string{"ps"}, selector...)...)), "")
	l.T.Cleanup(func() {
		cleanBuildInputResources(l, engine, selector)
		l.RemoveTrees("tmp")
		_, err := os.Lstat(l.Path("tmp"))

		l.Equal(errors.Is(err, fs.ErrNotExist), true)
	})

	buildOptions := []string{"--pull=never"}

	// Bound direct builds; wrapped builds must receive their limits from Devcorator.
	if !wrapped {
		buildOptions = append(buildOptions, "--jobs=1", "--memory=512m")
	}

	l.JSON("source/project/child/.devcontainer/devcontainer.json", map[string]any{
		"build":           map[string]any{"context": scenario.context, "dockerfile": "../Containerfile", "options": buildOptions},
		"workspaceFolder": "/fixture",
		"workspaceMount":  "source=${localWorkspaceFolder},target=/fixture,type=bind,readonly",
		"containerUser":   "root", "remoteUser": "root", "updateRemoteUserUID": false, "userEnvProbe": "none",
		"runArgs": []string{"--name=" + targetName, "--cpus=1", "--memory=512m", "--pids-limit=128", "--security-opt=label=disable"},
	})
	l.JSON("source/project/child/.devcontainer/devcontainer-lock.json", map[string]any{"features": map[string]any{}})
	l.Write("source/project/child/Containerfile", []byte(fmt.Sprintf("FROM %s\nUSER 0\n%s\n", labtest.Base, scenario.copyLine)), 0644)
	l.Write("source/project/child/resource", []byte("ordinary project resource\n"), 0644)
	l.Write("source/project/shared/payload", []byte("allowed parent-context payload\n"), 0644)
	l.Write("source/project/excluded", []byte(excludedInput), 0644)

	if scenario.wantFailure {
		l.Write("source/project/parent-only", []byte(outsideInput), 0644)
	}

	if scenario.containerIgnore != "" {
		l.Write("source/project/.containerignore", []byte(scenario.containerIgnore), 0644)
	}

	if scenario.dockerIgnore != "" {
		l.Write("source/project/.dockerignore", []byte(scenario.dockerIgnore), 0644)
	}

	l.JSON("source/profile/devcontainer.json", map[string]any{"features": map[string]any{"./first": map[string]any{}, "./second": map[string]any{}}})
	l.JSON("source/profile/first/devcontainer-feature.json", map[string]any{"id": "first", "name": "First marker", "version": "1.0.0"})
	l.JSON("source/profile/second/devcontainer-feature.json", map[string]any{
		"id": "second", "name": "Second marker", "version": "1.0.0", "installsAfter": []string{"./first"},
	})
	for _, name := range []string{"first", "second"} {
		path := filepath.Join(l.Repo, "tests/native-cli/fixture/build-inputs", name+".sh")
		script, err := os.ReadFile(path)

		labtest.Must(l.T, err)
		l.Write("source/profile/"+name+"/install.sh", script, 0755)
	}

	l.Write("source/profile/second/payload", []byte("allowed profile resource\n"), 0644)
	l.Run("git-init", "git", "-C", l.Path("source/project"), "init", "-q")
	l.Run("git-add", "git", "-C", l.Path("source/project"), "add", "--all")

	source := l.Path("source")
	sealBuildSources(l, source)

	before := buildSourceSnapshot(l, source)
	gitBefore := l.Run("source-git-before", "git", "-C", l.Path("source/project"), "status", "--porcelain=v1", "--untracked-files=all")

	l.JSON("source-before.json", before)
	l.T.Cleanup(func() {
		after := buildSourceSnapshot(l, source)
		l.JSON("source-after.json", after)
		gitAfter := l.Cleanup("git", "-C", l.Path("source/project"), "status", "--porcelain=v1", "--untracked-files=all")
		l.JSON("source-git-after.json", gitAfter)
		l.Equal(after, before)
		l.Equal(gitAfter, strings.TrimSpace(gitBefore))
	})

	args := []string{"up", "--workspace-folder", workspace, "--config", config,
		"--docker-path", parent.Path("bin/podman"), "--docker-compose-path", "/usr/bin/false",
		"--mount-workspace-git-root=false", "--log-level", "debug",
		"--id-label", "devcontainer.local_folder=" + workspace, "--id-label", "devcorator.build-inputs=" + targetName}

	if wrapped {
		args = append(args, "--overlay", profile)

		if scenario.legacy {
			args = append(args, "--buildkit=never")
		}
	} else {
		args = append(args, "--no-lockfile")
	}

	out, log, err := l.Command(labtest.Context(), "up", program, args...)
	code := 0

	if scenario.wantFailure {
		var exit *exec.ExitError

		if !errors.As(err, &exit) || exit.ExitCode() <= 0 {
			l.T.Fatalf("expected native build failure: %v; inspect %s/up.log", err, l.Dir)
		}

		code = exit.ExitCode()
		l.Contains(log, "parent-only")
		l.Contains(log, "no such file or directory")
		l.Equal(strings.TrimSpace(l.Run("failed-targets", engine, append([]string{"ps"}, selector...)...)), "")
	} else if err != nil {
		l.T.Fatalf("up: %v; inspect %s/up.log", err, l.Dir)
	}

	checkBuildTrace(l, scenario, workspace, wrapped)

	if !scenario.wantFailure {
		checkBuildTarget(l, engine, workspace, targetName, out, wrapped)
	}

	l.T.Logf("%s %s exit=%d evidence=%s", scenario.name, mode, code, l.Dir)
	return code
}

func sealBuildSources(l *labtest.Lab, root string) {
	labtest.Must(l.T, filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		info, err := entry.Info()

		if err != nil {
			return err
		}

		return os.Chmod(path, info.Mode().Perm()&^0222)
	}))

	var denied []string

	labtest.Must(l.T, filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		probe, flags := path, os.O_WRONLY

		if entry.IsDir() {
			probe, flags = filepath.Join(path, ".write-probe"), os.O_WRONLY|os.O_CREATE|os.O_EXCL
		}

		f, err := os.OpenFile(probe, flags, 0600)

		if err == nil {
			_ = f.Close()

			if entry.IsDir() {
				_ = os.Remove(probe)
			}

			return fmt.Errorf("source is writable: %s", path)
		}

		if !errors.Is(err, fs.ErrPermission) {
			return err
		}

		denied = append(denied, path)
		return nil
	}))

	probe, err := os.CreateTemp(l.Path("tmp"), "write-probe-")

	labtest.Must(l.T, err)
	labtest.Must(l.T, probe.Close())
	labtest.Must(l.T, os.Remove(probe.Name()))
	l.JSON("access.json", map[string]any{"sourceWriteDenied": denied, "writableStaging": l.Path("tmp"), "writableOutput": l.Dir})
}

func buildSourceSnapshot(l *labtest.Lab, root string) map[string]string {
	snapshot := l.Snapshot(root)

	labtest.Must(l.T, filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || !entry.IsDir() {
			return err
		}

		info, err := entry.Info()

		if err == nil {
			snapshot[path] = info.Mode().String()
		}

		return err
	}))

	return snapshot
}

func buildTraceFiles(l *labtest.Lab, pattern string) []string {
	files, err := filepath.Glob(l.Path("trace/" + pattern))

	labtest.Must(l.T, err)
	return files
}

func checkBuildTrace(l *labtest.Lab, scenario buildInputsCase, workspace string, wrapped bool) {
	engines := buildTraceFiles(l, "engine-build.*")
	context := filepath.Clean(filepath.Join(workspace, ".devcontainer", scenario.context))
	legacy := wrapped && scenario.legacy
	var contexts []string
	var featureContexts []string
	var scratchTag string
	var scratchMappings []string

	for _, file := range engines {
		if strings.HasSuffix(file, ".owned-tags") {
			continue
		}

		data, err := os.ReadFile(file)

		labtest.Must(l.T, err)

		argv := strings.Split(strings.TrimSuffix(string(data), "\x00"), "\x00")

		if wrapped {
			l.Equal(slices.Contains(argv, "--jobs=1"), true)
			l.Equal(slices.Contains(argv, "--memory=512m"), true)
		}

		if legacy {
			l.Equal(argv[1], "build")
		} else {
			l.Equal(argv[1:3], []string{"buildx", "build"})
		}

		actual := argv[len(argv)-1]

		if !filepath.IsAbs(actual) {
			actual = filepath.Join(argv[0], actual)
		}

		tags, err := os.ReadFile(file + ".owned-tags")

		labtest.Must(l.T, err)

		tag := strings.TrimSpace(string(tags))

		if strings.HasPrefix(tag, "devcorator-feature-content-") {
			l.Equal(legacy, true)
			l.Equal(scratchTag, "")
			l.Equal(strings.HasPrefix(actual, l.Path("tmp")+string(os.PathSeparator)), true)
			scratchTag = tag
			continue
		}

		contexts = append(contexts, actual)

		for _, argument := range argv {
			if folder, mapped := strings.CutPrefix(argument, "dev_containers_feature_content_source="); mapped {
				featureContexts = append(featureContexts, folder)
			} else if tag, mapped := strings.CutPrefix(argument, "dev_container_feature_content_temp=container-image://"); mapped {
				scratchMappings = append(scratchMappings, tag)
			}
		}
	}

	l.Equal(contexts, []string{context})

	if legacy {
		l.Equal(scratchTag != "", true)
		l.Equal(scratchMappings, []string{scratchTag})
	} else {
		l.Equal(scratchTag, "")
		l.Equal(len(scratchMappings), 0)
	}

	if wrapped && !legacy {
		l.Equal(len(featureContexts), 1)
		l.Equal(strings.HasPrefix(featureContexts[0], l.Path("tmp")+string(os.PathSeparator)), true)
	} else {
		l.Equal(len(featureContexts), 0)
	}

	nativeCalls := buildTraceFiles(l, "native-up.*.files")

	if wrapped {
		l.Equal(len(nativeCalls), 1)

		stem := strings.TrimSuffix(nativeCalls[0], ".files")
		forbidden, err := os.ReadFile(stem + ".forbidden")

		labtest.Must(l.T, err)
		l.Equal(string(forbidden), "")

		allowed, err := os.ReadFile(stem + ".allowed")

		labtest.Must(l.T, err)
		l.Contains(string(allowed), l.Path("tmp/devcorator-effective-"))
	} else {
		l.Equal(len(nativeCalls), 0)
	}
}

func checkBuildTarget(l *labtest.Lab, engine, workspace, owner, out string, wrapped bool) {
	result := labtest.Decode[struct{ Outcome, ContainerID string }](l.T, []byte(out))
	l.Equal(result.Outcome, "success")
	l.Equal(len(result.ContainerID), 64)

	type target struct {
		labtest.Container
		Mounts []struct {
			Source, Destination string
			RW                  bool
		}
	}

	targets := labtest.Decode[[]target](l.T, []byte(l.Run("inspect-target", engine, "inspect", result.ContainerID)))

	l.Equal(len(targets), 1)
	l.Equal(targets[0].ID, result.ContainerID)
	l.Equal(targets[0].Config.Labels["devcorator.build-inputs"], owner)
	l.Equal(len(targets[0].Mounts), 1)
	l.Equal(targets[0].Mounts[0].Source, workspace)
	l.Equal(targets[0].Mounts[0].Destination, "/fixture")
	l.Equal(targets[0].Mounts[0].RW, false)
	l.Equal(l.Run("parent-payload", engine, "exec", result.ContainerID, "cat", "/build-proof/shared/payload"), "allowed parent-context payload\n")
	l.Equal(l.Run("project-resource", engine, "exec", result.ContainerID, "cat", "/fixture/resource"), "ordinary project resource\n")
	l.Run("excluded-file-absent", engine, "exec", result.ContainerID, "test", "!", "-e", "/build-proof/excluded")
	l.Run("outside-file-absent", engine, "exec", result.ContainerID, "test", "!", "-e", "/build-proof/parent-only")
	l.Run("excluded-bytes-absent", engine, "exec", result.ContainerID, "sh", "-c",
		`grep -arlF "$1" /build-proof; test "$?" -eq 1`, "sh", strings.TrimSpace(excludedInput))
	l.Reject("target-source-write", "Read-only file system", engine, "exec", result.ContainerID, "touch", "/fixture/.write-probe")

	if wrapped {
		l.Equal(l.Run("profile-payload", engine, "exec", result.ContainerID, "cat", "/profile-payload"), "allowed profile resource\n")
	} else {
		l.Run("no-profile-payload", engine, "exec", result.ContainerID, "test", "!", "-e", "/profile-payload")
	}
}

func cleanBuildInputResources(l *labtest.Lab, engine string, selector []string) {
	query := append([]string{"ps"}, selector...)
	ids := strings.Fields(l.Cleanup(engine, query...))

	for _, id := range ids {
		l.Cleanup(engine, "rm", "-f", id)
		byID := l.Cleanup(engine, "ps", "-aq", "--no-trunc", "--filter", "id="+id)

		if byID != "" {
			l.T.Errorf("owned container still present by exact ID: %s", id)
		}
	}

	remaining := l.Cleanup(engine, query...)
	l.JSON("container-cleanup.json", map[string]any{"ownedIDs": ids, "remainingMatches": remaining})

	if remaining != "" {
		l.T.Errorf("owned containers still present: %s", remaining)
	}

	var removed []map[string]string

	for _, file := range buildTraceFiles(l, "engine-build.*.owned-tags") {
		data, err := os.ReadFile(file)

		labtest.Must(l.T, err)

		for _, tag := range strings.Fields(string(data)) {
			id := l.Cleanup(engine, "images", "-q", "--no-trunc", "--filter", "reference="+tag)

			if id != "" {
				l.Cleanup(engine, "image", "untag", id, tag)
			}

			remaining := l.Cleanup(engine, "images", "-q", "--no-trunc", "--filter", "reference="+tag)
			removed = append(removed, map[string]string{"tag": tag, "imageID": id, "remaining": remaining})

			if remaining != "" {
				l.T.Errorf("owned tag still present: %s", tag)
			}
		}
	}

	l.JSON("image-cleanup.json", removed)
}
