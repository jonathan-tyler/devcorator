package labtest

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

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
