package assets

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLegalFilesMatchRepository(t *testing.T) {
	for filename, embedded := range map[string]string{"LICENSE": License, "NOTICE": Notice} {
		source := filename
		if filename == "NOTICE" {
			source = "README.md"
		}
		data, err := os.ReadFile(filepath.Join("..", "..", source))
		if err != nil {
			t.Fatal(err)
		}
		canonical := strings.ReplaceAll(string(data), "\r\n", "\n")
		if filename == "NOTICE" {
			_, canonical, _ = strings.Cut(canonical, "\n## Copyright notice\n\n")
		}
		if canonical != strings.ReplaceAll(embedded, "\r\n", "\n") {
			t.Errorf("update app/assets/legal/%s to match the repository copy", filename)
		}
	}
}
