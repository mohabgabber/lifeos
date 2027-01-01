package fixtures

import (
	"bytes"
	"encoding/json"
	"lifeos/backend"
	"lifeos/backend/internal/platform"
	"net/http"
	"net/http/httptest"
	"testing"
)

func SettingsClient(t *testing.T, s *platform.Server) func(string, string, platform.Fields, int) platform.Fields {
	t.Helper()
	return SettingsRoutesClient(t, backend.Handler(s))
}

func SettingsRoutesClient(t *testing.T, api http.Handler) func(string, string, platform.Fields, int) platform.Fields {
	t.Helper()
	call := func(member, path string, body platform.Fields, status int) platform.Fields {
		t.Helper()
		method := "GET"
		if body != nil {
			method = "POST"
		}
		data, _ := json.Marshal(body)
		r := httptest.NewRequest(method, "/api/"+path, bytes.NewReader(data))
		r.Header.Set("X-Ledger", "1")
		r.Header.Set("Authorization", "Bearer "+member)
		w := httptest.NewRecorder()
		api.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s status %d want %d", path, w.Code, status)
		}
		var out platform.Fields
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	return call
}
