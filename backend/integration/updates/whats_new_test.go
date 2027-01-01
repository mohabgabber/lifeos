package updates

import (
	"bytes"
	"encoding/json"
	"lifeos/backend"
	integrationfixtures "lifeos/backend/integration/fixtures"
	"lifeos/backend/internal/platform"
	updatespkg "lifeos/backend/updates"
	"net/http/httptest"
	"os"
	"testing"
	"time"
)

func TestWhatsNewManifest(t *testing.T) {
	var notes struct {
		Version    string
		Highlights []struct{ Title, Text, Icon string }
	}
	b, e := os.ReadFile("../../../app/assets/updates/notes.json")
	if e != nil || json.Unmarshal(b, &notes) != nil || !updatespkg.UpdateVersion.MatchString(notes.Version) || len(notes.Highlights) == 0 || len(notes.Highlights) > 5 {
		t.Fatal("Add up to five highlights to app/assets/updates/notes.json", e)
	}
	pub, e := os.ReadFile("../../../app/pubspec.yaml")
	if e != nil || !bytes.Contains(pub, []byte("version: "+notes.Version+"+")) {
		t.Fatal("Update highlights for this release", e)
	}
	titles := map[string]bool{}
	for _, n := range notes.Highlights {
		if n.Title == "" || n.Text == "" || n.Icon == "" || titles[n.Title] {
			t.Fatal("invalid update highlight")
		}
		titles[n.Title] = true
	}
}

func TestWhatsNewReceipt(t *testing.T) {
	db := integrationfixtures.FinanceTestDatabase(t)
	s := platform.Server{Db: db, Zone: time.UTC, PasswordSlots: make(chan struct{}, 2)}
	api := backend.Handler(&s)
	if _, err := db.Exec("INSERT INTO sessions VALUES($1,'one',now()+interval '1 hour')", platform.Digest("phone")); err != nil {
		t.Fatal(err)
	}
	call := func(actor, version string, receipt any, code int) platform.Fields {
		t.Helper()
		body, _ := json.Marshal(platform.Fields{"version": version, "receipt": receipt})
		req := httptest.NewRequest("POST", "/api/v1/whats-new", bytes.NewReader(body))
		req.Header.Set("X-Ledger", "1")
		if actor != "" {
			req.Header.Set("Authorization", "Bearer "+actor)
		}
		w := httptest.NewRecorder()
		api.ServeHTTP(w, req)
		var out platform.Fields
		if w.Code != code || json.Unmarshal(w.Body.Bytes(), &out) != nil {
			t.Fatalf("status %d %s", w.Code, w.Body.String())
		}
		return out
	}
	const version = "1.61.0"
	call("", version, "", 401)
	call("one", "invalid", "", 400)
	receipt := call("one", version, "", 200)["receipt"]
	if receipt == nil {
		t.Fatal("no receipt")
	}
	call("two", version, receipt, 403)
	call("phone", version, receipt, 403)
	call("one", "1.62.0", receipt, 403)
	call("one", version, receipt, 200)
	call("one", version, receipt, 200)
	if call("phone", version, "", 200)["seen"] != true || call("two", version, "", 200)["seen"] != nil || call("one", "1.62.0", "", 200)["seen"] != nil {
		t.Fatal("incorrect account/version scope")
	}
}
