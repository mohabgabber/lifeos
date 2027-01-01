package fixtures

import (
	"bytes"
	"encoding/json"
	"lifeos/backend"
	"lifeos/backend/internal/platform"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func DiaryFixture(t *testing.T) (*platform.Server, func(string, string, platform.Fields, int) platform.Fields) {
	t.Helper()
	t.Setenv("LIFEOS_SECURITY_KEY", platform.RandomID())
	s := &platform.Server{Db: FinanceTestDatabase(t), Zone: time.UTC, PasswordSlots: make(chan struct{}, 2)}
	api := backend.Handler(s)
	return s, func(user, path string, body platform.Fields, code int) platform.Fields {
		t.Helper()
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodPost, "/api/v1/"+path, bytes.NewReader(raw))
		req.Header.Set("Authorization", "Bearer "+user)
		req.Header.Set("X-Ledger", "1")
		w := httptest.NewRecorder()
		api.ServeHTTP(w, req)
		if w.Code != code {
			t.Fatalf("%s expected %d got %d %s", path, code, w.Code, w.Body.String()[:min(120, w.Body.Len())])
		}
		var result platform.Fields
		if err = json.Unmarshal(w.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		return result
	}
}
