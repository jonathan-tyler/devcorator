package infrastructure

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"
)

type startupDiagnostics struct {
	output      io.Writer
	mutex       sync.Mutex
	phase       string
	line        []byte
	discardLine bool
}

func (diagnostics *startupDiagnostics) Write(data []byte) (int, error) {
	diagnostics.mutex.Lock()
	defer diagnostics.mutex.Unlock()

	written, err := diagnostics.output.Write(data)
	diagnostics.observe(data[:written])

	return written, err
}

func (diagnostics *startupDiagnostics) observe(data []byte) {
	const maxPhaseLine = 4096

	for len(data) != 0 {
		part, rest, end := bytes.Cut(data, []byte{'\n'})
		data = rest

		if len(diagnostics.line)+len(part) > maxPhaseLine {
			diagnostics.discardLine = true
		}

		if !diagnostics.discardLine {
			diagnostics.line = append(diagnostics.line, part...)

			if end {
				if phase := announcedStartupPhase(string(diagnostics.line)); phase != "" {
					diagnostics.phase = phase
				}
			}
		}

		if end {
			diagnostics.line = diagnostics.line[:0]
			diagnostics.discardLine = false
		}
	}
}

func (diagnostics *startupDiagnostics) reportStopped() {
	diagnostics.mutex.Lock()
	defer diagnostics.mutex.Unlock()

	// Stderr may be the terminal just handed to the stopped child.
	_ = withSIGTTOUBlocked(func() error {
		if len(diagnostics.line) != 0 || diagnostics.discardLine {
			fmt.Fprintln(diagnostics.output)
		}

		_, err := fmt.Fprintf(diagnostics.output, "devcorator: native startup process stopped (last confirmed phase: %s). To cancel, run kill -TERM %d from another terminal.\n",
			diagnostics.phase, os.Getpid())

		return err
	})
}

// The admitted CLI announces lifecycle hooks before running them. An
// announcement identifies the phase, not the state or outcome of the hook.
func announcedStartupPhase(line string) string {
	var announcement string

	if timestamp, text, found := strings.Cut(line, "] "); found && strings.HasPrefix(timestamp, "[") {
		if _, err := time.Parse(time.RFC3339Nano, timestamp[1:]); err != nil {
			return ""
		}

		announcement = strings.TrimSuffix(text, "\r")
	} else if strings.HasPrefix(line, "{") {
		var event struct {
			Type string
			Text string
		}

		if json.Unmarshal([]byte(line), &event) != nil || event.Type != "raw" {
			return ""
		}

		text, bold := strings.CutPrefix(event.Text, "\x1b[1m")
		text, framed := strings.CutSuffix(text, "\x1b[0m\r\n\r\n")

		if !bold || !framed {
			return ""
		}

		announcement = text
	}

	body, announced := strings.CutPrefix(announcement, "Running the ")
	phase, origin, identified := strings.Cut(body, " from ")
	origin, terminated := strings.CutSuffix(origin, "...")

	if !announced || !identified || !terminated ||
		(origin != "devcontainer.json" && !(strings.HasPrefix(origin, "Feature '") && strings.HasSuffix(origin, "'"))) {
		return ""
	}

	switch phase {
	case "onCreateCommand", "updateContentCommand", "postCreateCommand", "postStartCommand", "postAttachCommand":
		return phase
	default:
		return ""
	}
}
