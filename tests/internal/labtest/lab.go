// Package labtest supports the live publication and profile scenarios in this repository.
// It is not part of the application and never substitutes for the native executable or engine.
package labtest

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"debug/buildinfo"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

const Base = "registry.access.redhat.com/hi/core-runtime@sha256:c6126191efaf01758b5d4ef1ce35e4f5cce5fa994ca0e9168c8699d4e46d7a5f"

const supportedCLIPin = "components/overlayprofiles/internal/core/devcontainer-cli-version.txt"

var runContext = context.Background()

func Context() context.Context { return runContext }

// Main lets catchable interruption cancel the active process and reach Go cleanup.
func Main(m *testing.M) {
	ctx, cancel := context.WithCancel(context.Background())
	signals := make(chan os.Signal, 1)
	var interrupted atomic.Int32

	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	runContext = ctx

	go func() {
		select {
		case received := <-signals:
			code := int32(130)

			if received == syscall.SIGTERM {
				code = 143
			}

			interrupted.Store(code)
			cancel()
		case <-ctx.Done():
		}
	}()

	code := m.Run()
	signal.Stop(signals)
	cancel()

	if exitCode := interrupted.Load(); exitCode != 0 {
		code = int(exitCode)
	}

	os.Exit(code)
}

type Lab struct {
	T     *testing.T
	Repo  string
	Dir   string
	Owner string
	Env   []string
}

// Open requires explicit live opt-in. Ordinary go test ./... remains engine independent.
func Open(t *testing.T, directory, owner string) *Lab {
	t.Helper()

	if os.Getenv("DEVCORATOR_LIVE") != "1" {
		t.Skip("live scenario: use the maintained exercise.sh inside the canonical development lab")
	}

	_, err := os.Stat("/run/.containerenv")

	if err != nil || os.Getuid() == 0 || os.Getenv("HOME") != "/home/nonroot" {
		t.Fatal("live scenarios require the canonical nonroot development lab")
	}

	if directory == "" || owner == "" || !filepath.IsAbs(directory) || strings.ContainsAny(owner, "/\n ,") {
		t.Fatal("supply an absolute owned output directory and a unique resource owner")
	}

	root, err := exec.Command("git", "rev-parse", "--show-toplevel").Output()

	Must(t, err)

	repo := strings.TrimSpace(string(root))
	l := &Lab{T: t, Repo: repo, Dir: directory, Owner: owner, Env: os.Environ()}

	return l
}

func Must(t *testing.T, err error) {
	t.Helper()

	if err != nil {
		t.Fatal(err)
	}
}

func (l *Lab) Path(name string) string { return filepath.Join(l.Dir, name) }

func (l *Lab) With(t *testing.T) *Lab {
	child := *l
	child.T = t
	return &child
}

func (l *Lab) Setenv(key, value string) {
	prefix := key + "="
	filtered := make([]string, 0, len(l.Env)+1)

	for _, entry := range l.Env {
		if !strings.HasPrefix(entry, prefix) {
			filtered = append(filtered, entry)
		}
	}

	l.Env = append(filtered, prefix+value)
}

func (l *Lab) Write(name string, data []byte, mode os.FileMode) {
	l.T.Helper()
	Must(l.T, os.MkdirAll(filepath.Dir(l.Path(name)), 0700))
	Must(l.T, os.WriteFile(l.Path(name), data, mode))
}

func (l *Lab) Read(name string) []byte {
	l.T.Helper()

	data, err := os.ReadFile(l.Path(name))

	Must(l.T, err)
	return data
}

func (l *Lab) JSON(name string, value any) {
	l.T.Helper()

	data, err := json.MarshalIndent(value, "", "  ")

	Must(l.T, err)
	l.Write(name, append(data, '\n'), 0600)
}

func Decode[T any](t *testing.T, data []byte) T {
	t.Helper()

	var value T

	Must(t, json.Unmarshal(data, &value))
	return value
}

func (l *Lab) Equal(got, want any) {
	l.T.Helper()

	if !reflect.DeepEqual(got, want) {
		l.T.Fatalf("got %v; want %v", got, want)
	}
}

func (l *Lab) Contains(got, want string) {
	l.T.Helper()

	if !strings.Contains(got, want) {
		l.T.Fatalf("missing %q; inspect scenario output in %s", want, l.Dir)
	}
}

// Command captures streams separately so failure JSON and diagnostics have independent oracles.
func (l *Lab) Command(ctx context.Context, name, program string, args ...string) (string, string, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)

	defer cancel()

	stopCancellation := context.AfterFunc(runContext, cancel)

	defer stopCancellation()

	command := exec.CommandContext(ctx, program, args...)

	command.Dir = l.Repo
	command.Env = l.Env
	command.WaitDelay = 5 * time.Second
	command.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}

	command.Cancel = func() error {
		err := syscall.Kill(-command.Process.Pid, syscall.SIGKILL)

		if err == syscall.ESRCH {
			return os.ErrProcessDone
		}

		return err
	}

	var out, diagnostics bytes.Buffer

	command.Stdout = &out
	command.Stderr = &diagnostics

	started := time.Now().UTC()
	err := command.Run()

	l.Write(name+".json", out.Bytes(), 0600)
	l.Write(name+".log", diagnostics.Bytes(), 0600)
	l.Write(name+".command.txt", []byte(fmt.Sprintf("start=%s finish=%s elapsed=%s command=%q args=%q result=%v\n", started.Format(time.RFC3339), time.Now().UTC().Format(time.RFC3339), time.Since(started), program, args, err)), 0600)
	return out.String(), diagnostics.String(), err
}

func (l *Lab) Run(name, program string, args ...string) string {
	l.T.Helper()

	out, _, err := l.Command(runContext, name, program, args...)

	if err != nil {
		l.T.Fatalf("%s: %v; inspect %s.{log,json}", name, err, l.Path(name))
	}

	return out
}

func (l *Lab) Reject(name, diagnostic, program string, args ...string) {
	l.T.Helper()

	out, log, err := l.Command(runContext, name, program, args...)

	if err == nil {
		l.T.Fatalf("%s unexpectedly succeeded", name)
	}

	l.Equal(strings.TrimSpace(out), "")
	l.Contains(log, diagnostic)
}

// Cleanup commands deliberately do not inherit the interrupted scenario context.
func (l *Lab) Cleanup(program string, args ...string) string {
	l.T.Helper()
	out, err := l.cleanupCommand(program, args...)

	if err != nil {
		l.T.Errorf("cleanup %s %q: %v (output omitted; owned run %s)", program, args, err, l.Dir)
	}

	return out
}

func (l *Lab) cleanupCommand(program string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)

	defer cancel()

	command := exec.CommandContext(ctx, program, args...)

	command.Dir = l.Repo
	command.Env = l.Env

	out, err := command.CombinedOutput()

	return strings.TrimSpace(string(out)), err
}

func (l *Lab) Copy(source, destination string) {
	l.T.Helper()

	err := filepath.WalkDir(source, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}

		relative, err := filepath.Rel(source, path)

		if err != nil {
			return err
		}

		target := filepath.Join(destination, relative)

		if entry.IsDir() {
			return os.MkdirAll(target, 0700)
		}

		info, err := entry.Info()

		if err != nil {
			return err
		}

		if !info.Mode().IsRegular() {
			return fmt.Errorf("unexpected nonregular fixture: %s", path)
		}

		data, err := os.ReadFile(path)

		if err != nil {
			return err
		}

		return os.WriteFile(target, data, info.Mode().Perm())
	})

	Must(l.T, err)
}

func Digest(data []byte) string { return fmt.Sprintf("sha256:%x", sha256.Sum256(data)) }

func (l *Lab) Snapshot(paths ...string) map[string]string {
	l.T.Helper()

	result := map[string]string{}

	for _, root := range paths {
		Must(l.T, filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
			if err != nil || entry.IsDir() {
				return err
			}

			data, err := os.ReadFile(path)

			if err != nil {
				return err
			}

			info, err := entry.Info()

			if err != nil {
				return err
			}

			result[path] = info.Mode().String() + " " + Digest(data)
			return nil
		}))
	}

	return result
}

func (l *Lab) ProtectRepository() {
	l.T.Helper()

	files := strings.Split(strings.TrimSuffix(l.Run("tracked-files", "git", "ls-files", "-z"), "\x00"), "\x00")
	paths := make([]string, len(files))

	for i, file := range files {
		paths[i] = filepath.Join(l.Repo, file)
	}

	before := l.Snapshot(paths...)

	l.JSON("repository.before.json", before)
	l.T.Cleanup(func() { l.Equal(l.Snapshot(paths...), before) })
}

func (l *Lab) supportedCLIVersion() string {
	l.T.Helper()
	data, err := os.ReadFile(filepath.Join(l.Repo, supportedCLIPin))

	Must(l.T, err)
	return strings.TrimSpace(string(data))
}

func (l *Lab) ExpectedCLIVersion() string {
	if expected := os.Getenv("DEV_TEST_CLI_VERSION"); expected != "" {
		return expected
	}

	return l.supportedCLIVersion()
}

func (l *Lab) CheckCLIVersion() string {
	l.T.Helper()
	native, err := exec.LookPath("devcontainer")

	Must(l.T, err)
	l.Equal(strings.TrimSpace(l.Run("cli-version", native, "--version")), l.ExpectedCLIVersion())
	return native
}

func (l *Lab) Binary(selected string) string {
	l.T.Helper()

	binary := selected
	candidate := l.ExpectedCLIVersion() != l.supportedCLIVersion()

	if candidate && binary == "" {
		l.T.Fatal("candidate checks require an explicitly selected test-only binary")
	}

	if binary == "" {
		binary = l.Path("devcorator")
		l.Run("native-build", "env", "CGO_ENABLED=0", "go", "build", "-o", binary, "./cmd/devcorator")
	}

	l.Run("native-build-info", "go", "version", "-m", binary)

	revision := strings.TrimSpace(l.Run("native-revision", "git", "rev-parse", "HEAD"))
	status := l.Run("native-status", "git", "status", "--porcelain=v1", "--untracked-files=all")
	info, err := buildinfo.ReadFile(binary)

	Must(l.T, err)
	l.Equal(info.Path, "github.com/jonathan-tyler/devcorator/cmd/devcorator")

	settings := map[string]string{}

	for _, setting := range info.Settings {
		settings[setting.Key] = setting.Value
	}

	l.Equal(settings["vcs.revision"], revision)
	l.Run("native-tracked-source", "git", "diff", "--exit-code", "--no-ext-diff", "--no-textconv", revision, "--")

	if candidate {
		l.Equal(status, "")
		l.Equal(settings["vcs.modified"], "true")
	} else if status == "" {
		l.Equal(settings["vcs.modified"], "false")
	} else {
		l.T.Log("working-tree status recorded; native revision and tracked source verified separately")
	}

	data, err := os.ReadFile(binary)

	Must(l.T, err)
	l.Write("native-digest.txt", []byte(Digest(data)+"\n"), 0600)
	return binary
}

// RemoveTrees removes only invocation-owned fixture contents, then empty directories deepest first.
func (l *Lab) RemoveTrees(names ...string) {
	l.T.Helper()

	for _, name := range names {
		root := l.Path(name)
		var directories []string

		err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
			if os.IsNotExist(err) && path == root {
				return nil
			}

			if err != nil {
				return err
			}

			if entry.IsDir() {
				directories = append(directories, path)
				return nil
			}

			return os.Remove(path)
		})

		if err != nil {
			l.T.Errorf("remove owned tree %s: %v", root, err)
			continue
		}

		for i := len(directories) - 1; i >= 0; i-- {
			if err := os.Remove(directories[i]); err != nil {
				l.T.Errorf("remove empty owned directory: %v", err)
			}
		}
	}
}

// ArchiveFile independently reads the published payload rather than trusting CLI metadata.
func (l *Lab) ArchiveFile(name, member string) []byte {
	l.T.Helper()

	data := l.Read(name)
	var payload io.Reader = bytes.NewReader(data)

	if bytes.HasPrefix(data, []byte{0x1f, 0x8b}) {
		compressed, err := gzip.NewReader(payload)

		Must(l.T, err)
		defer compressed.Close()
		payload = compressed
	}

	archive := tar.NewReader(payload)

	for {
		header, err := archive.Next()

		Must(l.T, err)

		if strings.TrimPrefix(header.Name, "./") == member {
			data, err := io.ReadAll(archive)

			Must(l.T, err)
			return data
		}
	}
}
