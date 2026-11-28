// Command capabilities checks installed behavior inside a synthetic agent target.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"
)

type capability struct {
	name string
	run  func(string) error
}

var checks = []capability{
	{"zsh", shell},
	{"opencode", openCode},
	{"imagemagick", imageTransform},
	{"tesseract", recognizeText},
	{"git", repository},
	{"delta", diff},
	{"vim", edit},
	{"configuration", configuration},
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(arguments []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("agent-capabilities", flag.ContinueOnError)
	flags.SetOutput(stderr)
	selected := flags.String("check", "all", "all, zsh, opencode, imagemagick, tesseract, git, delta, vim, configuration")

	if err := flags.Parse(arguments); err != nil {
		return 2
	}

	if flags.NArg() != 0 {
		fmt.Fprintln(stderr, "Unexpected arguments; use -check NAME (no required check may be skipped)")
		return 2
	}

	found := *selected == "all"

	for _, check := range checks {
		found = found || check.name == *selected
	}

	if !found {
		fmt.Fprintf(stderr, "Unknown required check %q; use -check all for the complete suite\n", *selected)
		return 2
	}

	home, err := os.UserHomeDir()

	if err != nil || home != "/home/nonroot" || os.Getuid() == 0 {
		fmt.Fprintf(stderr, "Run as the intended nonroot target user with HOME=/home/nonroot: uid=%d home=%q error=%v\n", os.Getuid(), home, err)
		return 1
	}

	fmt.Fprintf(stdout, "Target capabilities: uid=%d gid=%d home=%s\n", os.Getuid(), os.Getgid(), home)
	failed := false

	for _, check := range checks {
		if *selected != "all" && *selected != check.name {
			continue
		}

		err := temporaryCheck(check.run)

		if err != nil {
			fmt.Fprintf(stderr, "FAIL %s: %v\n", check.name, err)
			failed = true
		} else {
			fmt.Fprintf(stdout, "PASS %s\n", check.name)
		}
	}

	if failed {
		return 1
	}

	return 0
}

func temporaryCheck(check func(string) error) (err error) {
	directory, err := os.MkdirTemp("", "agent-capability-")

	if err != nil {
		return err
	}

	defer func() {
		err = errors.Join(err, os.RemoveAll(directory))
	}()

	return check(directory)
}

func command(directory, input, name string, arguments ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, arguments...)
	cmd.Dir = directory
	cmd.Stdin = strings.NewReader(input)
	cmd.Env = append(os.Environ(), "LC_ALL=C", "NO_COLOR=1", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null")
	output, err := cmd.CombinedOutput()

	if err != nil {
		return "", fmt.Errorf("%s %q: %w: %s", name, arguments, err, output)
	}

	return string(output), nil
}

func requireOutput(directory, input, expected, name string, arguments ...string) error {
	output, err := command(directory, input, name, arguments...)

	if err != nil {
		return err
	}

	if strings.TrimSpace(output) != expected {
		return fmt.Errorf("%s returned %q; want %q", name, output, expected)
	}

	return nil
}

func shell(directory string) error {
	return requireOutput(directory, "", "synthetic:vi", "zsh", "-f", "-c",
		`source "$HOME/.config/devcorator/agent.conf" || exit; print -r -- "$environment:$editor"`)
}

func openCode(directory string) error {
	output, err := command(directory, "", "opencode", "--version")

	if err != nil {
		return err
	}

	if !regexp.MustCompile(`^1\.[0-9]+\.[0-9]+(?:\+[0-9A-Za-z.-]+)?$`).MatchString(strings.TrimSpace(output)) {
		return fmt.Errorf("OpenCode must report stable major 1; got %q", output)
	}

	return nil
}

func imageTransform(directory string) error {
	image := filepath.Join(directory, "small.png")
	_, err := command(directory, "", "magick", "-size", "8x6", "xc:red", "-resize", "4x3!", image)

	if err != nil {
		return err
	}

	return requireOutput(directory, "", "4x3", "magick", "identify", "-format", "%wx%h", image)
}

func recognizeText(directory string) error {
	image := filepath.Join(directory, "text.png")
	_, err := command(directory, "", "magick", "-size", "400x100", "xc:white", "-font", "DejaVu-Sans",
		"-pointsize", "48", "-fill", "black", "-gravity", "center", "-annotate", "0", "SYNTHETIC", image)

	if err != nil {
		return err
	}

	return requireOutput(directory, "", "SYNTHETIC", "tesseract", image, "stdout", "-l", "eng", "--psm", "7")
}

func repository(directory string) error {
	if _, err := command(directory, "", "git", "-c", "init.defaultBranch=main", "init", "."); err != nil {
		return err
	}

	if err := os.WriteFile(filepath.Join(directory, "marker"), []byte("before\n"), 0600); err != nil {
		return err
	}

	if _, err := command(directory, "", "git", "add", "marker"); err != nil {
		return err
	}

	if _, err := command(directory, "", "git", "-c", "user.name=Synthetic", "-c", "user.email=synthetic@example.invalid", "commit", "-m", "Add marker"); err != nil {
		return err
	}

	return requireOutput(directory, "", "before", "git", "show", "HEAD:marker")
}

func diff(directory string) error {
	input := "diff --git a/marker b/marker\nindex 90be1f3..294186e 100644\n--- a/marker\n+++ b/marker\n@@ -1 +1 @@\n-before\n+after\n"
	output, err := command(directory, input, "delta", "--paging=never", "--color-only")

	if err != nil {
		return err
	}

	plain := regexp.MustCompile(`\x1b\[[0-9;]*m`).ReplaceAllString(output, "")

	if !strings.Contains(plain, "-before") || !strings.Contains(plain, "+after") {
		return fmt.Errorf("Delta did not render the known removed/added lines: %q", output)
	}

	return nil
}

func edit(directory string) error {
	path := filepath.Join(directory, "edit")

	if err := os.WriteFile(path, []byte("before\n"), 0600); err != nil {
		return err
	}

	if _, err := command(directory, "", "vi", "-u", "NONE", "-i", "NONE", "-n", "-es", path, "-c", "%s/before/after/", "-c", "wq"); err != nil {
		return err
	}

	data, err := os.ReadFile(path)

	if err != nil || string(data) != "after\n" {
		return fmt.Errorf("Vim edit: got %q, error=%v; want after\\n", data, err)
	}

	return nil
}

func configuration(_ string) error {
	for relative, expected := range map[string]string{
		".vimrc":                        "set nocompatible\nset backspace=indent,eol,start\n",
		".config/devcorator/agent.conf": "environment=synthetic\neditor=vi\n",
	} {
		path := filepath.Join("/home/nonroot", relative)
		data, err := os.ReadFile(path)

		if err != nil || string(data) != expected {
			return fmt.Errorf("rendered %s: got %q, error=%v; want %q", relative, data, err, expected)
		}

		if err := ownedMode(path, 0644); err != nil {
			return err
		}
	}

	for _, relative := range []string{".config", ".config/devcorator"} {
		if err := ownedMode(filepath.Join("/home/nonroot", relative), 0755); err != nil {
			return err
		}
	}

	return nil
}

func ownedMode(path string, mode os.FileMode) error {
	info, err := os.Lstat(path)

	if err != nil {
		return err
	}

	stat, ok := info.Sys().(*syscall.Stat_t)

	if !ok || int(stat.Uid) != os.Getuid() || int(stat.Gid) != os.Getgid() || info.Mode().Perm() != mode || info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("%s must belong to uid=%d gid=%d with mode %o and not be a link; got %v", path, os.Getuid(), os.Getgid(), mode, info)
	}

	return nil
}
