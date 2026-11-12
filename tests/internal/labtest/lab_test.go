package labtest

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPublishedPayloadAcceptsPlainAndGzipTar(t *testing.T) {
	var plain bytes.Buffer
	archive := tar.NewWriter(&plain)
	payload := []byte("Hello from the first revision.\n")

	Must(t, archive.WriteHeader(&tar.Header{Name: "./message.txt", Mode: 0644, Size: int64(len(payload))}))

	_, err := archive.Write(payload)

	Must(t, err)
	Must(t, archive.Close())

	var compressed bytes.Buffer
	gz := gzip.NewWriter(&compressed)

	_, err = gz.Write(plain.Bytes())

	Must(t, err)
	Must(t, gz.Close())

	for name, content := range map[string][]byte{"plain": plain.Bytes(), "gzip": compressed.Bytes()} {
		t.Run(name, func(t *testing.T) {
			l := &Lab{T: t, Dir: t.TempDir()}

			l.Write("payload", content, 0600)
			l.Equal(l.ArchiveFile("payload", "message.txt"), payload)
		})
	}
}

func TestEnvironmentReplacementDoesNotMutateParent(t *testing.T) {
	parent := &Lab{Env: []string{"HOME=/home/nonroot", "TMPDIR=/before"}}
	child := parent.With(t)

	child.Setenv("TMPDIR", "/after")
	child.Equal(parent.Env, []string{"HOME=/home/nonroot", "TMPDIR=/before"})
	child.Equal(child.Env, []string{"HOME=/home/nonroot", "TMPDIR=/after"})
}

func TestFixtureCopySnapshotAndBoundedRemoval(t *testing.T) {
	l := &Lab{T: t, Dir: t.TempDir()}

	l.Write("original/resource", []byte("synthetic payload\n"), 0644)
	l.Copy(l.Path("original"), l.Path("copy"))
	l.Equal(l.Read("copy/resource"), []byte("synthetic payload\n"))

	before := l.Snapshot(l.Path("copy"))

	l.Equal(strings.HasPrefix(before[l.Path("copy/resource")], "-rw-r--r-- sha256:"), true)
	l.Write("copy/resource", []byte("changed\n"), 0644)

	if before[l.Path("copy/resource")] == l.Snapshot(l.Path("copy"))[l.Path("copy/resource")] {
		t.Fatal("snapshot failed to detect changed fixture bytes")
	}

	l.RemoveTrees("copy")

	_, err := os.Stat(l.Path("copy"))

	l.Equal(os.IsNotExist(err), true)
	l.Equal(l.Read(filepath.Join("original", "resource")), []byte("synthetic payload\n"))
}
