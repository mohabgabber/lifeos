package syncdata

import (
	"context"
	"lifeos/backend"
	integrationfixtures "lifeos/backend/integration/fixtures"
	"lifeos/backend/internal/platform"
	musicmodel "lifeos/backend/music/model"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestRecoveryIsSeparateFromAuthenticator(t *testing.T) {
	t.Setenv("LIFEOS_SECURITY_KEY", platform.RandomID())
	db := integrationfixtures.FinanceTestDatabase(t)
	if _, err := db.Exec("INSERT INTO lifeos_authenticator(member,encrypted,active) VALUES('one','synthetic',true); INSERT INTO lifeos_recovery(member,hash) VALUES('one','unrelated')"); err != nil {
		t.Fatal(err)
	}
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if err := platform.SaveVersion(context.Background(), tx, "one", "music", "mix", "playlist", 1, musicmodel.MusicMix{Name: "Quiet morning"}, true); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	var id string
	var body []byte
	if err := db.QueryRow("SELECT id,body FROM lifeos_record_history WHERE member='one'").Scan(&id, &body); err != nil || strings.Contains(string(body), "Quiet morning") {
		t.Fatal("missing or unprotected recovery copy", err)
	}
	s := platform.Server{Db: db, Zone: time.UTC}
	api := backend.Handler(&s)
	do := func(actor, body string, want int) string {
		t.Helper()
		r := httptest.NewRequest("POST", "/api/v1/settings/recovery", strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+actor)
		r.Header.Set("X-Ledger", "1")
		w := httptest.NewRecorder()
		api.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("got %d for %s: %s", w.Code, actor, w.Body.String())
		}
		return w.Body.String()
	}
	if !strings.Contains(do("one", `{"op":"list"}`, 200), "Quiet morning") || strings.Contains(do("two", `{"op":"list"}`, 200), "Quiet morning") {
		t.Fatal("history scope")
	}
	purge := `{"op":"purge","confirm":true,"id":"` + id + `"}`
	do("two", purge, 404)
	do("one", purge, 200)
	var auth, versions int
	if err := db.QueryRow("SELECT (SELECT count(*) FROM lifeos_recovery),(SELECT count(*) FROM lifeos_record_history)").Scan(&auth, &versions); err != nil || auth != 1 || versions != 0 {
		t.Fatal("authenticator or record retention changed unexpectedly", err)
	}
}
