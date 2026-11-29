package infrastructure

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"

	"github.com/jonathan-tyler/devcorator/internal/jsonc"
)

func rewriteFeatureOrdering(directory string, references map[string]string) error {
	path := filepath.Join(directory, "devcontainer-feature.json")
	data, err := os.ReadFile(path)

	if os.IsNotExist(err) {
		return nil
	}

	if err != nil {
		return err
	}

	parsed := bytes.Clone(data)

	// Parsing locates edits only. Native handling owns metadata validity, including malformed values.
	if _, err := jsonc.Normalize(parsed); err != nil || !json.Valid(parsed) {
		return nil
	}

	// The complete syntax check above makes token decoding safe without imposing a metadata schema.
	decoder := json.NewDecoder(bytes.NewReader(parsed))
	opening, _ := decoder.Token()

	if opening != json.Delim('{') {
		return nil
	}

	var ordering json.RawMessage
	var offset int

	for decoder.More() {
		key, _ := decoder.Token()
		var value json.RawMessage

		_ = decoder.Decode(&value)

		if key == "installsAfter" {
			ordering = value
			offset = int(decoder.InputOffset()) - len(value)
		}
	}

	if len(ordering) == 0 || ordering[0] != '[' {
		return nil
	}

	decoder = json.NewDecoder(bytes.NewReader(ordering))
	_, _ = decoder.Token()

	var rewritten bytes.Buffer
	copied := 0

	for decoder.More() {
		var value json.RawMessage

		_ = decoder.Decode(&value)

		var reference string

		if json.Unmarshal(value, &reference) != nil {
			continue
		}

		staged, selected := references[reference]

		if !selected || staged == reference {
			continue
		}

		end := offset + int(decoder.InputOffset())
		start := end - len(value)
		replacement, _ := json.Marshal(staged)
		rewritten.Write(data[copied:start])
		rewritten.Write(replacement)
		copied = end
	}

	if copied == 0 {
		return nil
	}

	info, err := os.Stat(path)

	if err != nil {
		return err
	}

	// Replace the owned staged file rather than truncating a potentially read-only copy.
	if err := os.Remove(path); err != nil {
		return err
	}

	rewritten.Write(data[copied:])
	return os.WriteFile(path, rewritten.Bytes(), info.Mode().Perm())
}
