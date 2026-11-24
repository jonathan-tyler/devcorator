package runtimemounts_test

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestNativeMountDelegation(t *testing.T) {
	if testing.Short() || os.Getenv("MOUNT_SYSTEM_LIVE") != "1" {
		t.Skip("requires explicit live mount environment")
	}

	s := newSystem(t)
	s.must("build-product", "go", "build", "-trimpath", "-o", s.binary, "./cmd/devcorator")
	s.fixture()
	s.text(s.root+"/literal\"quote/payload", "literal quote source\n")
	s.text(s.root+"/comma,source/payload", "synthetic-readonly-"+s.prefix+"\n")

	for _, scenario := range []struct {
		name  string
		mount any
		valid bool
	}{
		{"destination-alias", "type=bind,source=" + s.root + "/readonly,dest=/delegation,readonly", true},
		{"quoted-source", "type=bind,\"source=" + s.root + "/comma,source\",target=/delegation,readonly", true},
		{"workspace-variable", "type=bind,source=" + s.root + "/readonly,target=${containerWorkspaceFolder}/delegation,readonly", true},
		{"repeated-access", "type=bind,source=" + s.root + "/readonly,target=/delegation,readonly,ro", false},
		{"literal-quote", "type=bind,source=" + s.root + "/literal\"quote,target=/delegation,readonly", false},
		{"invalid-option", "type=bind,source=" + s.root + "/readonly,target=/delegation,not-a-native-option", false},
		{"missing-source", "type=bind,source=" + s.root + "/absent,target=/delegation,readonly", false},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			parent := s.t
			s.t = t

			defer func() { s.t = parent }()

			mounts := []any{scenario.mount}
			s.writeProfile(mounts)

			for _, operation := range []string{"read-configuration", "build", "up"} {
				before := s.inputs()
				s.nativeConfig(mounts)
				native, nativeDiagnostic, nativeErr := s.run(scenario.name+"-native-"+operation, "devcontainer", s.arguments(operation, scenario.name+"-native", false)...)
				s.write(s.config, s.project)
				wrapped, wrappedDiagnostic, wrappedErr := s.run(scenario.name+"-wrapped-"+operation, s.binary, s.arguments(operation, scenario.name+"-wrapped", true)...)
				s.assertInputs(before)

				if operation == "up" {
					for identity, data := range map[string][]byte{scenario.name + "-native": native, scenario.name + "-wrapped": wrapped} {
						var result struct {
							ContainerID string `json:"containerId"`
						}

						if json.Unmarshal(data, &result) == nil && len(result.ContainerID) == 64 {
							s.subjects[identity] = result.ContainerID
							s.write(s.root+"/subjects.json", s.subjects)
							s.must(identity+"-inspect", "podman", "inspect", result.ContainerID)
							s.must(identity+"-name", "podman", "rename", result.ContainerID, s.prefix+"-"+identity)
						}
					}
				}

				if (nativeErr == nil) != (wrappedErr == nil) {
					t.Errorf("%s native/wrapped outcomes differ: %v / %v\nnative: %s\nwrapped: %s", operation, nativeErr, wrappedErr, nativeDiagnostic, wrappedDiagnostic)
				}

				if operation != "up" && nativeErr != nil {
					t.Fatalf("native %s oracle failed before runtime: %v %s", operation, nativeErr, nativeDiagnostic)
				}

				if bytes.Contains(wrappedDiagnostic, []byte("mount string")) {
					t.Error("wrapper imposed native mount grammar")
				}

				if operation == "read-configuration" && nativeErr == nil && wrappedErr == nil {
					var left, right struct{ Configuration map[string]any }

					if json.Unmarshal(native, &left) != nil || json.Unmarshal(wrapped, &right) != nil {
						t.Fatal("invalid configuration response")
					}

					a, _ := json.Marshal(left.Configuration["mounts"])
					b, _ := json.Marshal(right.Configuration["mounts"])

					if !bytes.Equal(a, b) {
						t.Fatalf("mount declaration changed: %s / %s", a, b)
					}
				}

				if operation == "up" && (nativeErr == nil) != scenario.valid {
					t.Fatalf("unexpected native validity: %v %s", nativeErr, nativeDiagnostic)
				}

				if operation == "up" && scenario.valid && wrappedErr == nil {
					destination := "/delegation"

					if scenario.name == "workspace-variable" {
						destination = "/workspace/delegation"
					}

					for _, role := range []string{"native", "wrapped"} {
						id := s.subjects[scenario.name+"-"+role]
						out := s.must(role+"-delegated-bytes", "podman", "exec", id, "cat", destination+"/payload")

						if strings.TrimSpace(string(out)) != "synthetic-readonly-"+s.prefix {
							t.Fatal("native alias changed mounted bytes")
						}

						found := false

						for _, mount := range s.inspect(id).Mounts {
							if mount.Destination == destination {
								found = mount.Type == "bind" && !mount.RW
							}
						}

						if !found {
							t.Fatal("delegated mount lost destination or read-only access")
						}
					}
				}
			}
		})
	}

	s.write(s.root+"/delegation-passed.json", map[string]any{"revision": os.Getenv("MOUNT_SYSTEM_REVISION"), "subjects": s.subjects})
}
