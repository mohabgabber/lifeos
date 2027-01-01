package assets

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLegalFilesMatchRepository(t *testing.T) {
	for filename, embedded := range map[string]string{"LICENSE": License, "NOTICE": Notice} {
		data, err := os.ReadFile(filepath.Join("..", "..", filename))
		if err != nil {
			t.Fatal(err)
		}
		if string(data) != embedded {
			t.Errorf("update app/assets/legal/%s to match the repository copy", filename)
		}
	}
}
