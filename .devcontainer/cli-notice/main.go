// dev-cli-notice is an optional development-start availability notice, never an updater.
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/jonathan-tyler/devcorator/components/overlayprofiles"
)

const metadataURL = "https://registry.npmjs.org/@devcontainers%2fcli/latest"

func main() {
	cache, err := os.UserCacheDir()

	if err != nil {
		return
	}

	stat, err := os.ReadFile("/proc/1/stat")

	if err != nil {
		return
	}

	boot, err := os.ReadFile("/proc/sys/kernel/random/boot_id")
	fields := strings.Fields(string(stat)[strings.LastIndex(string(stat), ")")+1:])

	if err != nil || len(fields) < 20 {
		return
	}

	// PID 1's kernel start time changes on container restart, unlike its filesystem.
	start := strings.TrimSpace(string(boot)) + ":" + fields[19]
	client := &http.Client{
		Timeout: 3 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	notice(client, filepath.Join(cache, "devcorator", "cli-notice-start"), start, os.Stderr)
}

func notice(client *http.Client, state, start string, output io.Writer) {
	if err := os.MkdirAll(filepath.Dir(state), 0700); err != nil {
		return
	}

	file, err := os.OpenFile(state, os.O_CREATE|os.O_RDWR, 0600)

	if err != nil {
		return
	}

	defer file.Close()

	if syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		return
	}

	defer syscall.Flock(int(file.Fd()), syscall.LOCK_UN)

	previous, err := io.ReadAll(io.LimitReader(file, 256))

	if err != nil || string(previous) == start {
		return
	}

	// Mark before lookup: failed upstream requests are not retried during the same start.
	if file.Truncate(0) != nil {
		return
	}

	if _, err := file.WriteAt([]byte(start), 0); err != nil {
		return
	}

	response, err := client.Get(metadataURL)

	if err != nil {
		return
	}

	defer response.Body.Close()

	if response.StatusCode != http.StatusOK {
		return
	}

	data, err := io.ReadAll(io.LimitReader(response.Body, 65537))

	if err != nil || len(data) > 65536 {
		return
	}

	var metadata struct {
		Name    string `json:"name"`
		Version string `json:"version"`
	}

	if json.Unmarshal(data, &metadata) != nil || metadata.Name != "@devcontainers/cli" {
		return
	}

	pin := overlayprofiles.SupportedDevContainerCLI()

	if newerStable(metadata.Version, pin) {
		fmt.Fprintf(output, "Dev Container CLI availability: pinned %s; newer stable %s is available. Availability only; no dependency was changed.\n", pin, metadata.Version)
	}
}

var stableVersion = regexp.MustCompile(`^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(\+[0-9A-Za-z-]+(\.[0-9A-Za-z-]+)*)?$`)

func newerStable(candidate, pin string) bool {
	if !stableVersion.MatchString(candidate) || !stableVersion.MatchString(pin) {
		return false
	}

	available, baseline := stableVersion.FindStringSubmatch(candidate), stableVersion.FindStringSubmatch(pin)

	for index := 1; index <= 3; index++ {
		left, leftErr := strconv.ParseUint(available[index], 10, 64)
		right, rightErr := strconv.ParseUint(baseline[index], 10, 64)

		if leftErr != nil || rightErr != nil {
			return false
		}

		if left != right {
			return left > right
		}
	}

	return false
}
