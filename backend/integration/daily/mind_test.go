package daily

import (
	"bytes"
	"encoding/json"
	"lifeos/backend"
	dailymodel "lifeos/backend/daily/model"
	integrationfixtures "lifeos/backend/integration/fixtures"
	"lifeos/backend/internal/platform"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestMindPrivateScopes(t *testing.T) {
	t.Setenv("LIFEOS_SECURITY_KEY", platform.RandomID())
	db := integrationfixtures.FinanceTestDatabase(t)
	s := platform.Server{Db: db, Zone: time.UTC, PasswordSlots: make(chan struct{}, 2)}
	api := backend.Handler(&s)
	do := func(user, path string, body any, status int) platform.Fields {
		t.Helper()
		raw, _ := json.Marshal(body)
		r := httptest.NewRequest("POST", "/api/v1/"+path, bytes.NewReader(raw))
		r.Header.Set("X-Ledger", "1")
		r.Header.Set("Authorization", "Bearer "+user)
		w := httptest.NewRecorder()
		api.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s expected %d got %d", path, status, w.Code)
		}
		var data platform.Fields
		if err := json.Unmarshal(w.Body.Bytes(), &data); err != nil {
			t.Fatal(err)
		}
		return data
	}
	empty := platform.Fields{}
	entry := dailymodel.MindRecord{Kind: "Reflection", Text: "private fixture", At: time.Now().UnixMilli()}
	do("one", "mind/save", platform.Fields{"entry": entry}, 400)
	log := do("one", "mind-journal/save", platform.Fields{"entry": entry}, 200)
	for _, q := range [][2]string{{"one", "mind/list"}, {"two", "mind-journal/list"}} {
		if len(do(q[0], q[1], empty, 200)["items"].([]any)) > 0 {
			t.Fatal("private entry leaked")
		}
	}
	var raw []byte
	if e := db.QueryRow("SELECT payload FROM lifeos_item WHERE id=$1", log["id"]).Scan(&raw); e != nil || bytes.Contains(raw, []byte(entry.Text)) {
		t.Fatal("private entry storage")
	}
	do("one", "mind-journal/save", platform.Fields{"entry": entry, "id": log["id"], "version": 0}, 409)
	if _, err := db.Exec("INSERT INTO sessions(digest,member,expires) VALUES($1,'one',now()+interval '1 hour')", platform.Digest("extra")); err != nil {
		t.Fatal(err)
	}
	create := platform.Fields{"command": "start", "plan": dailymodel.DefaultFocus().Plan}
	one := do("one", "mind/timer", create, 200)
	two := do("extra", "mind/timer", create, 200)
	if two["stale"] != true || one["version"] != two["version"] {
		t.Fatal("stale timer overwrote current timer")
	}
	for _, app := range []string{"mind-journal", "mind"} {
		if _, err := db.Exec("INSERT INTO lifeos_app_lock(member,app,verifier) VALUES('one',$1,'fixture')", app); err != nil {
			t.Fatal(err)
		}
		do("one", "mind-journal/list", empty, 423)
		if _, err := db.Exec("INSERT INTO lifeos_app_grant(session_key,member,app,expires) VALUES($1,'one',$2,now()+interval '10 minutes')", platform.Digest("one"), app); err != nil {
			t.Fatal(err)
		}
	}
	do("extra", "mind-journal/access", empty, 423)
	if len(do("one", "mind-journal/list", empty, 200)["items"].([]any)) != 1 {
		t.Fatal("journal unavailable")
	}
	do("one", "mind/lock", empty, 200)
	do("one", "mind-journal/list", empty, 423)
	var n int
	if err := db.QueryRow("SELECT count(*) FROM lifeos_app_grant WHERE member='one'").Scan(&n); err != nil || n != 0 {
		t.Fatal("grant remained")
	}
	entry.Kind = "Mood"
	if entry.Validate("mind") == nil {
		t.Fatal("journal entry accepted under mood")
	}
	if (dailymodel.FocusPlan{Work: 20, Rest: 10, Long: 8, Every: 1, Rounds: 40, Goal: 20, Label: strings.Repeat("x", 300)}).Valid() {
		t.Fatal("unbounded session")
	}
}
