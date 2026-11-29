package infrastructure

import (
	"context"
	"fmt"
	"path"
	"regexp"
	"strings"
)

type authAccount struct {
	UID         string
	GID         string
	Directories []string
}

func (native NativeEnvironment) authBinding(ctx context.Context, image string, config map[string]any, name string) (string, authAccount, error) {
	user, _ := config["remoteUser"].(string)
	containerUser, _ := config["containerUser"].(string)

	if user == "" {
		user = containerUser
	}

	if !regexp.MustCompile(`^[a-z_][a-z0-9_-]*$`).MatchString(user) || user == "root" || (containerUser != "" && containerUser != user) {
		return "", authAccount{}, fmt.Errorf("auth binding requires one declared nonroot remote/container user with a real home")
	}

	if config["updateRemoteUserUID"] != false {
		return "", authAccount{}, fmt.Errorf("auth binding requires updateRemoteUserUID=false for the declared account")
	}

	if _, err := native.command(ctx, "podman", "image", "inspect", image); err != nil {
		if _, err := native.command(ctx, "podman", "pull", "--platform=linux/amd64", image); err != nil {
			return "", authAccount{}, err
		}
	}

	// Query only account metadata in the image, never host auth or secret contents.
	output, err := native.command(ctx, "podman", "run", "--rm", "--name", name+"-account-probe", "--network=none", "--read-only",
		"--cpus=1", "--memory=128m", "--pids-limit=64", "--user", user, "--entrypoint", "/bin/sh", image,
		"-c", `id -u; id -g; getent passwd "$(id -u)"; printf '%s\n' "${XDG_DATA_HOME-}" "${HOME-}"`)

	if err != nil {
		return "", authAccount{}, fmt.Errorf("resolve supported auth account: %w", err)
	}

	lines := strings.Split(strings.TrimSuffix(string(output), "\n"), "\n")

	if len(lines) != 5 || lines[0] == "0" {
		return "", authAccount{}, fmt.Errorf("auth account must resolve to a nonroot uid/gid and real home")
	}

	account := strings.Split(lines[2], ":")

	if len(account) != 7 || !path.IsAbs(account[5]) || account[5] == "/" {
		return "", authAccount{}, fmt.Errorf("auth account has no supported real home")
	}

	account[5] = path.Clean(account[5])

	dataHome := path.Join(account[5], ".local/share")

	if lines[4] != account[5] {
		return "", authAccount{}, fmt.Errorf("auth binding requires image HOME to match the declared user's real home")
	}

	if lines[3] != "" {
		dataHome = lines[3]
	}

	for _, field := range []string{"containerEnv", "remoteEnv"} {
		if environment, ok := config[field].(map[string]any); ok {
			if home, present := environment["HOME"]; present && home != account[5] {
				return "", authAccount{}, fmt.Errorf("auth binding requires HOME to match the declared user's real home")
			}

			if value, present := environment["XDG_DATA_HOME"]; present {
				text, ok := value.(string)

				if !ok || !path.IsAbs(text) || strings.Contains(text, "${") {
					return "", authAccount{}, fmt.Errorf("auth requires a concrete absolute XDG_DATA_HOME")
				}

				dataHome = text
			}
		}
	}

	target := path.Join(dataHome, "opencode/auth.json")

	if !path.IsAbs(dataHome) || strings.ContainsAny(target, ",\n\r") || strings.Contains(target, "${") {
		return "", authAccount{}, fmt.Errorf("auth path cannot be represented as a Podman mount target")
	}

	if !strings.HasPrefix(path.Clean(dataHome), strings.TrimSuffix(account[5], "/")+"/") {
		return "", authAccount{}, fmt.Errorf("supported auth data directory must be beneath the declared user's home")
	}

	var directories []string

	for directory := path.Dir(target); directory != account[5]; directory = path.Dir(directory) {
		directories = append([]string{directory}, directories...)
	}

	return fmt.Sprintf("--secret=%s,type=mount,target=%s,uid=%s,gid=%s,mode=0400", name, target, lines[0], lines[1]),
		authAccount{UID: lines[0], GID: lines[1], Directories: directories}, nil
}
