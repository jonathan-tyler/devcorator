package main

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jonathan-tyler/devcorator/components/overlayprofiles"
	"github.com/jonathan-tyler/devcorator/internal/clitest"
)

type officialMetadata struct {
	target    http.RoundTripper
	serverURL string
	t         *testing.T
}

func (metadata officialMetadata) RoundTrip(request *http.Request) (*http.Response, error) {
	if request.URL.String() != metadataURL {
		metadata.t.Errorf("unexpected metadata origin: %s", request.URL)
	}

	redirected, err := http.NewRequestWithContext(request.Context(), http.MethodGet, metadata.serverURL, nil)

	if err != nil {
		return nil, err
	}

	return metadata.target.RoundTrip(redirected)
}

func TestDevelopmentStartNotice(t *testing.T) {
	pin := overlayprofiles.SupportedDevContainerCLI()
	older, newer, nextMajor := clitest.ReleaseNeighbors(t, pin)
	release, _, _ := strings.Cut(pin, "+")

	for _, scenario := range []struct {
		name, version, body string
		code                int
		delay               time.Duration
		want                bool
	}{
		{name: "newer stable", version: newer, want: true},
		{name: "new major", version: nextMajor, want: true},
		{name: "equal", version: pin},
		{name: "older", version: older},
		{name: "prerelease", version: nextMajor + "-rc.1"},
		{name: "newer with build metadata", version: newer + "+test", want: true},
		{name: "equal with build metadata", version: release + "+test"},
		{name: "wrong package", body: fmt.Sprintf(`{"name":"other","version":%q}`, newer)},
		{name: "malformed", body: `{"version":`},
		{name: "invalid version", body: `{"name":"@devcontainers/cli","version":"01.91.0"}`},
		{name: "oversized", body: strings.Repeat(" ", 65537)},
		{name: "rate limited", code: http.StatusTooManyRequests},
		{name: "redirect", code: http.StatusFound},
		{name: "timeout", delay: 100 * time.Millisecond},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			body := scenario.body

			if scenario.version != "" {
				body = fmt.Sprintf(`{"name":"@devcontainers/cli","version":%q}`, scenario.version)
			}

			requests := 0
			server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
				requests++
				time.Sleep(scenario.delay)

				if scenario.code != 0 {
					writer.WriteHeader(scenario.code)
				}

				fmt.Fprint(writer, body)
			}))

			defer server.Close()
			client := &http.Client{
				Transport: officialMetadata{http.DefaultTransport, server.URL, t},
				Timeout:   50 * time.Millisecond,
			}

			state := filepath.Join(t.TempDir(), "notice-start")
			var output bytes.Buffer
			notice(client, state, "first-start", &output)
			notice(client, state, "first-start", &output)
			server.Close()

			if requests != 1 {
				t.Fatalf("same start looked up metadata %d times", requests)
			}

			if !scenario.want {
				if output.Len() != 0 {
					t.Fatalf("unexpected notice: %q", output.String())
				}

				return
			}

			want := fmt.Sprintf("pinned %s; newer stable %s is available", pin, scenario.version)

			if strings.Count(output.String(), "availability:") != 1 || !strings.Contains(output.String(), want) {
				t.Fatalf("expected one notice containing %q, got %q", want, output.String())
			}
		})
	}
}

func TestRestartAllowsAnotherNotice(t *testing.T) {
	pin := overlayprofiles.SupportedDevContainerCLI()
	_, newer, _ := clitest.ReleaseNeighbors(t, pin)
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		requests++
		fmt.Fprintf(writer, `{"name":"@devcontainers/cli","version":%q}`, newer)
	}))

	defer server.Close()
	client := &http.Client{Transport: officialMetadata{http.DefaultTransport, server.URL, t}}
	state := filepath.Join(t.TempDir(), "notice-start")
	var output bytes.Buffer
	notice(client, state, "first-start", &output)
	notice(client, state, "second-start", &output)

	want := fmt.Sprintf("pinned %s; newer stable %s is available", pin, newer)

	if requests != 2 || strings.Count(output.String(), "availability:") != 2 || strings.Count(output.String(), want) != 2 {
		t.Fatalf("restart did not make one new notice: requests=%d output=%s", requests, output.String())
	}
}

func TestOfflineStartDoesNotRetry(t *testing.T) {
	server := httptest.NewServer(http.NotFoundHandler())
	server.Close()
	client := &http.Client{Transport: officialMetadata{http.DefaultTransport, server.URL, t}, Timeout: time.Second}
	state := filepath.Join(t.TempDir(), "notice-start")
	var output bytes.Buffer
	notice(client, state, "offline-start", &output)
	notice(client, state, "offline-start", &output)

	if output.Len() != 0 {
		t.Fatalf("offline metadata generated a notice: %s", output.String())
	}
}
