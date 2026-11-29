package overlayprofiles_test

import (
	"context"
	"io"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jonathan-tyler/devcorator/components/overlayprofiles"
)

func TestOverlayProfileSyntaxContract(t *testing.T) {
	t.Setenv("PATH", "/nonexistent")

	for _, scenario := range []struct{ name, input, diagnostic string }{
		{"object", `{"features":{}}`, "Dev Container CLI admission:"},
		{"comments and trailing commas", "// heading\n{\"features\":{/* block */},}", "Dev Container CLI admission:"},
		{"quoted syntax and escapes", `{"name":"/* // ,} \\\"", "features":{}}`, "Dev Container CLI admission:"},
		{"empty object comma", `{,}`, "overlay profile requires native features"},
		{"empty features comma", `{"features":{,}}`, "Dev Container CLI admission:"},
		{"empty array comma", `{"features":{},"name":[,]}`, "overlay profile name must be a string"},
		{"missing member value", `{"features":,}`, "expected a JSONC object: invalid character '}'"},
		{"consecutive commas", `{"features":{},,}`, "expected a JSONC object: invalid character '}'"},
		{"leading comma", `, {}`, "expected a JSONC object: invalid character ','"},
		{"missing separator", `{"features":{} "name":2}`, "expected a JSONC object: invalid character"},
		{"unclosed comment", `{/*`, "unclosed JSONC comment"},
		{"comment error precedence", `{,} /*`, "unclosed JSONC comment"},
		{"invalid escape", `{"name":"\q"}`, "expected a JSONC object: invalid escape sequence"},
		{"unclosed string", `{"name":"text`, "expected a JSONC object: unexpected end of JSON input"},
		{"scalar", `"text"`, "expected a JSONC object: json: cannot unmarshal string"},
		{"array", `[]`, "expected a JSONC object: json: cannot unmarshal array"},
		{"null", `null`, "expected a JSONC object: <nil>"},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			workspace, profile := t.TempDir(), t.TempDir()
			path := filepath.Join(profile, "devcontainer.json")
			writeFile(t, path, scenario.input, 0600)
			_, err := overlayprofiles.CreateNativeOverlayProfilesComponent(io.Discard).Apply(context.Background(), overlayprofiles.OverlayProfilesApplyRequest{
				WorkspaceFolder: workspace, OverlayProfileFolder: profile,
			})

			if err == nil || !strings.Contains(err.Error(), scenario.diagnostic) {
				t.Fatalf("want %q: %v", scenario.diagnostic, err)
			}

			if strings.Contains(scenario.diagnostic, "JSONC") && !strings.Contains(err.Error(), "parse "+path+": ") {
				t.Fatalf("missing profile parse context: %v", err)
			}
		})
	}
}
