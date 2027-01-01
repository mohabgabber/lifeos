package daily

import (
	"bytes"
	"context"
	"encoding/json"
	"lifeos/backend"
	dailypkg "lifeos/backend/daily"
	dailyrecords "lifeos/backend/daily/records"
	dailysessions "lifeos/backend/daily/sessions"
	healthmodel "lifeos/backend/health/model"
	integrationfixtures "lifeos/backend/integration/fixtures"
	"lifeos/backend/internal/platform"
	"net/http/httptest"
	"testing"
	"time"
)

func TestDailyPrivacyAndRetries(t *testing.T) {
	t.Setenv("LIFEOS_SECURITY_KEY", platform.RandomID())
	db := integrationfixtures.FinanceTestDatabase(t)
	s := platform.Server{Db: db, Zone: time.UTC, PasswordSlots: make(chan struct{}, 2)}
	api := backend.Handler(&s)
	now := time.Now().UTC()
	do := func(user, op string, data any, status int) platform.Fields {
		t.Helper()
		b, e := json.Marshal(data)
		if e != nil {
			t.Fatal(e)
		}
		r := httptest.NewRequest("POST", "/api/v1/"+op, bytes.NewReader(b))
		r.Header.Set("Authorization", "Bearer "+user)
		r.Header.Set("X-Ledger", "1")
		w := httptest.NewRecorder()
		api.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s want %d got %d %.130s", op, status, w.Code, w.Body.String())
		}
		var response platform.Fields
		_ = json.Unmarshal(w.Body.Bytes(), &response)
		return response
	}
	board := dailypkg.DailyInput{Day: now.Format(time.DateOnly), Days: 7, Zone: "UTC"}
	sync := func(member string, status int, v ...dailyrecords.DailyChange) {
		b := board
		b.Changes = v
		do(member, "daily/sync", b, status)
	}
	old := healthmodel.HealthEntry{Name: "Glass", Type: "water", At: now, End: now, Value: 230, Source: "manual", Zone: "UTC", External: "daily-migration-check"}
	do("two", "health/save", platform.Fields{"entry": old}, 200)
	rec := dailyrecords.DailyRecord{Title: "Sensitive event", Kind: "event", Source: "manual", Start: now.Add(15 * time.Minute).UnixMilli(), End: now.Add(time.Hour).UnixMilli(), Zone: "UTC", Reminder: 10}
	m := dailyrecords.DailyChange{Token: "test-retry-1", Entry: rec}
	sync("two", 200, m)
	sync("two", 200, m)
	result := do("two", "daily/board", board, 200)
	if len(result["items"].([]any)) != 1 || len(result["body"].(map[string]any)["entries"].([]any)) != 1 {
		t.Fatal("legacy data or replay")
	}
	if result["grants"].(platform.Fields)["health"].(platform.Fields)["widgetAllowed"] != true {
		t.Fatal("missing unprotected Body permission")
	}
	if _, e := db.Exec("INSERT INTO lifeos_app_lock(member,app,verifier) VALUES ('two','health','fixture')"); e != nil {
		t.Fatal(e)
	}
	if _, e := db.Exec("INSERT INTO lifeos_app_grant(session_key,member,app,expires) SELECT digest,member,'health',now()+interval '10 minutes' FROM sessions WHERE member='two'"); e != nil {
		t.Fatal(e)
	}
	unlocked := do("two", "daily/board", board, 200)
	if unlocked["body"] == nil || unlocked["grants"].(platform.Fields)["health"].(platform.Fields)["widgetAllowed"] != false {
		t.Fatal("temporary unlock exposed widget data")
	}
	if _, e := db.Exec("DELETE FROM lifeos_app_grant WHERE member='two' AND app='health'; DELETE FROM lifeos_app_lock WHERE member='two' AND app='health'"); e != nil {
		t.Fatal(e)
	}
	if _, ok := result["journal"]; ok {
		t.Fatal("journal leaked")
	}
	if len(do("one", "daily/board", board, 200)["items"].([]any)) != 0 {
		t.Fatal("private event visible to other member")
	}
	rec.Shared = true
	rec.Source = "Android calendar"
	sync("two", 400, dailyrecords.DailyChange{Token: "test-import-private", Entry: rec})
	rec.Source = "manual"
	rec.Title = "Shared"
	sync("two", 200, dailyrecords.DailyChange{Token: "test-shared", Entry: rec})
	shared := do("one", "daily/board", board, 200)["items"].([]any)
	if len(shared) != 1 {
		t.Fatal("missing shared event")
	}
	id := shared[0].(map[string]any)["id"].(string)
	sync("one", 404, dailyrecords.DailyChange{Token: "test-cross-delete", Remove: true, ID: id, Version: 1})
	rec.Kind = "sleep"
	sync("two", 400, dailyrecords.DailyChange{Token: "test-share-sleep", Entry: rec})
	rec.Shared = false
	sync("two", 200, dailyrecords.DailyChange{Token: "test-sleep", Entry: rec, External: "test/read/sleep"})
	if _, e := db.Exec("INSERT INTO lifeos_app_policy(app,member,enabled) SELECT 'health',owner,false FROM lifeos_item WHERE app='daily' AND id=$1 ON CONFLICT(app,member) DO UPDATE SET enabled=false", id); e != nil {
		t.Fatal(e)
	}
	locked := do("two", "daily/board", board, 200)
	if locked["grants"].(platform.Fields)["health"].(platform.Fields)["widgetAllowed"] != false || locked["body"] != nil || len(locked["items"].([]any)) != 2 {
		t.Fatal("health access bypassed")
	}
	sync("two", 403, dailyrecords.DailyChange{Token: "test-no-access", Entry: rec})
	if _, e := db.Exec("DELETE FROM lifeos_app_policy WHERE app='health' AND member=(SELECT owner FROM lifeos_item WHERE app='daily' AND id=$1)", id); e != nil {
		t.Fatal(e)
	}
	for i := 0; i < 2; i++ {
		if ok, e := dailysessions.DailyDue(&s, context.Background(), now.Add(time.Minute*6)); e != nil || !ok {
			t.Fatal("due", ok, e)
		}
	}
	var n int
	if e := db.QueryRow("SELECT count(*) FROM lifeos_notice WHERE app='daily'").Scan(&n); e != nil || n != 1 {
		t.Fatal("reminder consolidation", e, n)
	}
	board.Confirm = true
	do("two", "daily/purge", board, 200)
	sync("two", 200, m)
	fresh := do("two", "daily/board", board, 200)
	if len(fresh["items"].([]any)) != 0 || len(fresh["body"].(map[string]any)["entries"].([]any)) != 1 {
		t.Fatal("purge or stale retry affected old data")
	}
}
