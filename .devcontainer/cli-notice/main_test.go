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
	for _, scenario := range []struct {
		name, body string
		code       int
		delay      time.Duration
		want       bool
	}{
		{name: "newer stable", body: `{"name":"@devcontainers/cli","version":"0.91.0"}`, want: true},
		{name: "new major", body: `{"name":"@devcontainers/cli","version":"1.0.0"}`, want: true},
		{name: "equal", body: `{"name":"@devcontainers/cli","version":"0.90.0"}`},
		{name: "older", body: `{"name":"@devcontainers/cli","version":"0.89.9"}`},
		{name: "prerelease", body: `{"name":"@devcontainers/cli","version":"1.0.0-rc.1"}`},
		{name: "build metadata", body: `{"name":"@devcontainers/cli","version":"0.91.0+test"}`, want: true},
		{name: "wrong package", body: `{"name":"other","version":"1.0.0"}`},
		{name: "malformed", body: `{"version":`},
		{name: "invalid version", body: `{"name":"@devcontainers/cli","version":"01.91.0"}`},
		{name: "oversized", body: strings.Repeat(" ", 65537)},
		{name: "rate limited", code: http.StatusTooManyRequests},
		{name: "redirect", code: http.StatusFound},
		{name: "timeout", delay: 100 * time.Millisecond},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			requests := 0
			server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
				requests++
				time.Sleep(scenario.delay)

				if scenario.code != 0 {
					writer.WriteHeader(scenario.code)
				}

				fmt.Fprint(writer, scenario.body)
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

			if scenario.want != strings.Contains(output.String(), "pinned 0.90.0; newer stable") {
				t.Fatalf("notice wanted=%v, got %q", scenario.want, output.String())
			}

			if strings.Count(output.String(), "availability:") > 1 {
				t.Fatalf("duplicate notice: %s", output.String())
			}
		})
	}
}

func TestRestartAllowsAnotherNotice(t *testing.T) {
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		requests++
		fmt.Fprint(writer, `{"name":"@devcontainers/cli","version":"0.91.0"}`)
	}))

	defer server.Close()
	client := &http.Client{Transport: officialMetadata{http.DefaultTransport, server.URL, t}}
	state := filepath.Join(t.TempDir(), "notice-start")
	var output bytes.Buffer
	notice(client, state, "first-start", &output)
	notice(client, state, "second-start", &output)

	if requests != 2 || strings.Count(output.String(), "availability:") != 2 {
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
