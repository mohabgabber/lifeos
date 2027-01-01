package fixtures

import (
	"encoding/json"
	"testing"
)

func MustEncodeSnapshot(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
