// Generate a synthetic file proxy without external dependencies or credentials.
package main

import (
	"archive/zip"
	"fmt"
	"os"
	"path/filepath"
)

func main() {
	if err := generate(os.Args[1], os.Args[2]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func generate(root, module string) error {
	proxy := filepath.Join(root, "proxy", module, "@v")

	if err := os.MkdirAll(proxy, 0755); err != nil {
		return err
	}

	mod := "module " + module + "\n\ngo 1.27\n"
	files := map[string]string{
		"go.mod":   mod,
		"value.go": "package value\nfunc Value() string { return \"shared-cache-ok\" }\n",
	}

	for name, content := range map[string]string{
		"v1.0.0.mod":  mod,
		"v1.0.0.info": `{"Version":"v1.0.0","Time":"2026-01-01T00:00:00Z"}`,
		"list":        "v1.0.0\n",
	} {
		if err := os.WriteFile(filepath.Join(proxy, name), []byte(content), 0644); err != nil {
			return err
		}
	}

	f, err := os.Create(filepath.Join(proxy, "v1.0.0.zip"))

	if err != nil {
		return err
	}

	defer f.Close()
	w := zip.NewWriter(f)

	for name, content := range files {
		entry, err := w.Create(module + "@v1.0.0/" + name)

		if err != nil {
			return err
		}

		if _, err := entry.Write([]byte(content)); err != nil {
			return err
		}
	}

	return w.Close()
}
