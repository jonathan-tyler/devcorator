package assembledagent_test

import (
	"archive/tar"
	"bufio"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDummyAuthExcludedFromNamedArtifacts(t *testing.T) {
	directory := os.Getenv("OVERLAY_PROFILE_PROOF_DIR")

	if directory == "" {
		t.Skip("requires live assembled-agent runtime-auth observations")
	}

	assertDummyAuthExcluded(t, directory, os.Getenv("PROFILE_PUBLISHED_AGENT_PROOF") == "1")
}

func assertDummyAuthExcluded(t *testing.T, directory string, published bool) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(directory, "dummy-auth.json"))

	if err != nil {
		t.Fatal(err)
	}

	var auth struct {
		Synthetic struct {
			Key string `json:"key"`
		} `json:"synthetic"`
	}

	if err := json.Unmarshal(data, &auth); err != nil || len(auth.Synthetic.Key) != 64 {
		t.Fatal("expected generated dummy key (contents deliberately not reported)")
	}

	needle := []byte(auth.Synthetic.Key)
	classes := map[string][]string{
		"Feature source and packages":        {"overlay-profiles", "packages"},
		"project and effective build inputs": {"target-project/.devcontainer", "tmp"},
		"image archive and layers":           {"image.oci.tar"},
		"arguments and diagnostics":          {"native-arguments.txt", "fresh-inspect.json", "auth-inspect.json", "fresh.log", "restart.log", "attach.log", "failure.log", "missing.log", "auth.log", "image-build.log", "package.log", "auth-process.log", "auth-omitted-process.log"},
	}

	if published {
		for _, pattern := range []string{"*.log", "*.json", "*.tgz", "*.txt", "*.env"} {
			paths, err := filepath.Glob(filepath.Join(directory, pattern))

			if err != nil {
				t.Fatal(err)
			}

			for _, path := range paths {
				if filepath.Base(path) != "dummy-auth.json" {
					classes["published payloads and assembled diagnostics"] = append(classes["published payloads and assembled diagnostics"], filepath.Base(path))
				}
			}
		}
	}

	for class, paths := range classes {
		t.Run(class, func(t *testing.T) {
			files := 0

			for _, relative := range paths {
				err := filepath.WalkDir(filepath.Join(directory, relative), func(path string, entry os.DirEntry, walkError error) error {
					if walkError != nil {
						return walkError
					}

					if entry.IsDir() {
						return nil
					}

					input, err := os.Open(path)

					if err != nil {
						return err
					}

					defer input.Close()
					files++

					if strings.HasSuffix(path, ".tar") || strings.HasSuffix(path, ".tgz") {
						return scanArchive(input, needle)
					}

					return excludeBytes(input, needle)
				})

				if err != nil {
					t.Fatalf("%s: %v (dummy bytes not emitted)", relative, err)
				}
			}

			if files == 0 {
				t.Fatal("artifact class was not observed")
			}

			t.Logf("known dummy key absent from %d files in named class", files)
		})
	}
}

func scanArchive(input io.Reader, needle []byte) error {
	buffered := bufio.NewReader(input)
	magic, _ := buffered.Peek(2)
	var archive io.Reader = buffered

	if bytes.Equal(magic, []byte{0x1f, 0x8b}) {
		compressed, err := gzip.NewReader(buffered)

		if err != nil {
			return err
		}

		defer compressed.Close()
		archive = compressed
	}

	reader := tar.NewReader(archive)

	for {
		header, err := reader.Next()

		if err == io.EOF {
			return nil
		}

		if err != nil {
			return err
		}

		if header.Typeflag != tar.TypeReg {
			continue
		}

		content := bufio.NewReader(reader)
		magic, _ := content.Peek(2)

		if bytes.Equal(magic, []byte{0x1f, 0x8b}) {
			compressed, err := gzip.NewReader(content)

			if err != nil {
				return err
			}

			err = excludeBytes(compressed, needle)
			_ = compressed.Close()

			if err != nil {
				return err
			}
		} else if err := excludeBytes(content, needle); err != nil {
			return err
		}
	}
}

func excludeBytes(reader io.Reader, needle []byte) error {
	buffer := make([]byte, 64*1024+len(needle))
	retained := 0

	for {
		count, err := reader.Read(buffer[retained:])
		length := retained + count

		if bytes.Contains(buffer[:length], needle) {
			return errors.New("known dummy key found in forbidden artifact class")
		}

		if err == io.EOF {
			return nil
		}

		if err != nil {
			return err
		}

		retained = min(length, len(needle)-1)
		copy(buffer, buffer[length-retained:length])
	}
}
