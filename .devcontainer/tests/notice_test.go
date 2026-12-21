package environment_test

import (
	"bufio"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jonathan-tyler/devcorator/components/overlayprofiles"
	"github.com/jonathan-tyler/devcorator/internal/clitest"
)

func TestReadinessWithControlledOfficialMetadata(t *testing.T) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)

	if err != nil {
		t.Fatal(err)
	}

	template := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "Synthetic metadata CA"},
		DNSNames: []string{"registry.npmjs.org"}, IsCA: true, BasicConstraintsValid: true,
		KeyUsage:  x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature,
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
	}

	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)

	if err != nil {
		t.Fatal(err)
	}

	certificate := tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
	ca := filepath.Join(t.TempDir(), "metadata-ca.pem")

	if err := os.WriteFile(ca, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0600); err != nil {
		t.Fatal(err)
	}

	pin := overlayprofiles.SupportedDevContainerCLI()
	older, newer, _ := clitest.ReleaseNeighbors(t, pin)

	for _, scenario := range []struct {
		name, version, body string
		code                int
		delay               time.Duration
		want                bool
		offline             bool
	}{
		{name: "newer stable", version: newer, want: true},
		{name: "equal", version: pin},
		{name: "older", version: older},
		{name: "prerelease", version: newer + "-rc.1"},
		{name: "malformed", body: `{"version":`},
		{name: "rate limited", code: 429},
		{name: "timeout", delay: 4 * time.Second},
		{name: "offline", offline: true},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			body := scenario.body

			if scenario.version != "" {
				body = fmt.Sprintf(`{"name":"@devcontainers/cli","version":%q}`, scenario.version)
			}

			var requests atomic.Int32
			proxy := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
				if request.Method != http.MethodConnect || request.Host != "registry.npmjs.org:443" {
					t.Errorf("unexpected proxy destination: %s %s", request.Method, request.Host)
					writer.WriteHeader(http.StatusBadGateway)
					return
				}

				connection, _, err := writer.(http.Hijacker).Hijack()

				if err != nil {
					t.Error(err)
					return
				}

				defer connection.Close()
				_ = connection.SetDeadline(time.Now().Add(5 * time.Second))
				fmt.Fprint(connection, "HTTP/1.1 200 Connection Established\r\n\r\n")
				secure := tls.Server(connection, &tls.Config{Certificates: []tls.Certificate{certificate}, MinVersion: tls.VersionTLS12})
				metadata, err := http.ReadRequest(bufio.NewReader(secure))

				if err != nil {
					t.Error(err)
					return
				}

				defer metadata.Body.Close()

				if metadata.Host != "registry.npmjs.org" || metadata.URL.EscapedPath() != "/@devcontainers%2fcli/latest" {
					t.Errorf("unexpected official metadata request: %s %s", metadata.Host, metadata.URL)
				}

				requests.Add(1)
				time.Sleep(scenario.delay)
				code := scenario.code

				if code == 0 {
					code = http.StatusOK
				}

				response := &http.Response{
					StatusCode: code, ProtoMajor: 1, ProtoMinor: 1,
					Header: http.Header{"Content-Type": {"application/json"}},
					Body:   io.NopCloser(strings.NewReader(body)), ContentLength: int64(len(body)),
				}

				_ = response.Write(secure)
			}))

			defer proxy.Close()

			if scenario.offline {
				proxy.Close()
			}

			cache := t.TempDir()

			for attempt := 0; attempt < 2; attempt++ {
				ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
				command := exec.CommandContext(ctx, "dev-environment-check")
				command.Env = append(os.Environ(), "HTTPS_PROXY="+proxy.URL, "NO_PROXY=", "SSL_CERT_FILE="+ca,
					"SSL_CERT_DIR="+cache, "XDG_CACHE_HOME="+cache)
				stdout, err := command.StdoutPipe()

				if err != nil {
					cancel()
					t.Fatal(err)
				}

				var stderr strings.Builder
				command.Stderr = &stderr
				started := time.Now()

				if err := command.Start(); err != nil {
					cancel()
					t.Fatal(err)
				}

				var readyAt time.Time
				var output strings.Builder
				scanner := bufio.NewScanner(stdout)

				for scanner.Scan() {
					fmt.Fprintln(&output, scanner.Text())

					if strings.HasPrefix(scanner.Text(), "Ready:") {
						readyAt = time.Now()
					}
				}

				err = command.Wait()
				cancel()
				output.WriteString(stderr.String())

				// Bound the optional phase, not the existing engine readiness probe before it.
				if err != nil || scanner.Err() != nil || readyAt.IsZero() || time.Since(readyAt) > 5*time.Second {
					t.Fatalf("readiness failed/unbounded: %v %s", err, output.String())
				}

				wantCount := 0

				if scenario.want && attempt == 0 {
					wantCount = 1
				}

				if got := strings.Count(output.String(), "Dev Container CLI availability:"); got != wantCount {
					t.Fatalf("wanted %d availability notices, got %s", wantCount, output.String())
				}

				wantNotice := fmt.Sprintf("pinned %s; newer stable %s is available", pin, scenario.version)

				if wantCount == 1 && !strings.Contains(output.String(), wantNotice) {
					t.Fatalf("expected notice containing %q, got %s", wantNotice, output.String())
				}

				t.Logf("attempt=%d elapsed=%s optional-phase=%s output=%s", attempt, time.Since(started), time.Since(readyAt), output.String())
			}

			if !scenario.offline && requests.Load() != 1 {
				t.Fatalf("wanted one lookup per actual PID 1 start, got %d", requests.Load())
			}

			if installed := command(t, "devcontainer", "--version"); installed != pin {
				t.Fatalf("notice changed installed baseline: got %q, want %q", installed, pin)
			}
		})
	}
}
