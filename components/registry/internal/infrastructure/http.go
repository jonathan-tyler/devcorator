package infrastructure

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"
)

type HTTP struct{}

func (h HTTP) Ready(ctx context.Context, endpoint string) bool {
	// Probe the same IPv4 loopback address published by Podman, without proxy or redirect fallback.
	endpoint = strings.Replace(endpoint, "http://localhost:", "http://127.0.0.1:", 1)
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint+"/v2/", nil)

	if err != nil {
		return false
	}

	transport := &http.Transport{}
	defer transport.CloseIdleConnections()
	client := &http.Client{
		Timeout: time.Second, Transport: transport,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}

	response, err := client.Do(request)

	if err != nil {
		return false
	}

	defer response.Body.Close()
	return response.StatusCode == http.StatusOK && response.Header.Get("Docker-Distribution-Api-Version") == "registry/2.0"
}

func (h HTTP) Wait(ctx context.Context, endpoint string) error {
	ticker := time.NewTicker(200 * time.Millisecond)
	defer ticker.Stop()

	for {
		if h.Ready(ctx, endpoint) {
			return nil
		}

		select {
		case <-ctx.Done():
			return fmt.Errorf("readiness deadline: %w", ctx.Err())
		case <-ticker.C:
		}
	}
}
