package architecture_test

import (
	"encoding/json"
	"io"
	"os/exec"
	"strings"
	"testing"
)

func TestJSONCSyntaxDependencies(t *testing.T) {
	output, err := exec.Command("go", "list", "-deps", "-json", "../internal/jsonc").Output()

	if err != nil {
		t.Fatal(err)
	}

	decoder := json.NewDecoder(strings.NewReader(string(output)))
	ownerFound := false

	for {
		var item struct {
			ImportPath string
			Standard   bool
		}

		err := decoder.Decode(&item)

		if err == io.EOF {
			break
		}

		if err != nil {
			t.Fatal(err)
		}

		if item.ImportPath == module+"internal/jsonc" {
			ownerFound = true
		} else if !item.Standard {
			t.Errorf("JSONC syntax must depend only on the standard library, not %s", item.ImportPath)
		}
	}

	if !ownerFound {
		t.Fatal("JSONC syntax owner was not loaded")
	}
}
