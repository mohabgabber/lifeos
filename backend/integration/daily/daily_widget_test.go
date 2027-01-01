package daily

import (
	"bytes"
	"encoding/json"
	"lifeos/backend"
	dailypkg "lifeos/backend/daily"
	dailymodel "lifeos/backend/daily/model"
	dailyrecords "lifeos/backend/daily/records"
	healthmodel "lifeos/backend/health/model"
	integrationfixtures "lifeos/backend/integration/fixtures"
	"lifeos/backend/internal/platform"
	"net/http/httptest"
	"testing"
	"time"
)

func TestDailyWidgetSessionBoundary(t *testing.T) {
	t.Setenv("LIFEOS_SECURITY_KEY", platform.RandomID())
	db := integrationfixtures.FinanceTestDatabase(t)
	s := platform.Server{Db: db, Zone: time.UTC}
	api := backend.Handler(&s)
	do := func(auth, route string, body any, status int) platform.Fields {
		t.Helper()
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest("POST", "/api/v1/"+route, bytes.NewReader(raw))
		r.Header.Set("Authorization", auth)
		r.Header.Set("X-Ledger", "1")
		w := httptest.NewRecorder()
		api.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s HTTP %d, expected %d", route, w.Code, status)
		}
		var data platform.Fields
		if e := json.Unmarshal(w.Body.Bytes(), &data); e != nil {
			t.Fatal(e)
		}
		return data
	}
	exec := func(q string) {
		t.Helper()
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	issue := func(user string, keys ...string) string {
		t.Helper()
		data := do("Bearer "+user, "daily/widget", dailymodel.WidgetSelection{Cards: keys, Zone: "UTC"}, 200)
		token, _ := data["ticket"].(string)
		if len(token) != 43 || len(data) != 1 {
			t.Fatal("widget enrollment")
		}
		return token
	}
	view := func(ticket string, status int) platform.Fields {
		t.Helper()
		return do("Widget "+ticket, "daily/widget-refresh", platform.Fields{}, status)
	}
	now := time.Now().UTC()
	for _, x := range []struct {
		user  string
		value float64
	}{{"one", 888}, {"two", 230}} {
		e := healthmodel.HealthEntry{Name: "Hidden name", External: "widget-water-" + x.user, Type: "water", At: now, End: now, Value: x.value, Notes: "Hidden note", Zone: "UTC", Source: "manual"}
		do("Bearer "+x.user, "health/save", platform.Fields{"entry": e}, 200)
	}
	start := now.Add(16 * time.Minute).UnixMilli()
	rec := dailyrecords.DailyRecord{Title: "Hidden appointment", Kind: "appointment", Source: "manual", Start: start, End: start + 300000, Zone: "UTC"}
	do("Bearer two", "daily/sync", dailypkg.DailyInput{Day: now.Format(time.DateOnly), Days: 1, Zone: "UTC", Changes: []dailyrecords.DailyChange{{Token: "widget-integration-1", Entry: rec}}}, 200)
	for _, keys := range [][]string{{"Water", "Water"}, {"Journal"}, {"Water", "Focus", "Usage", "Steps"}} {
		do("Bearer two", "daily/widget", dailymodel.WidgetSelection{Cards: keys, Zone: "UTC"}, 400)
	}
	a := issue("two", "Planner", "Water", "Steps")
	do("Bearer "+a, "daily/board", platform.Fields{}, 401)
	do("Bearer two", "daily/widget-refresh", platform.Fields{}, 401)
	do("Widget "+a, "daily/widget-refresh", platform.Fields{"cards": []string{"Focus"}}, 400)
	first := view(a, 200)
	raw, _ := json.Marshal(first)
	if len(first) != 4 || bytes.Contains(raw, []byte("Hidden")) || bytes.Contains(raw, []byte(a)) {
		t.Fatal("excess fields")
	}
	cells := first["cards"].([]any)
	if len(cells) != 3 || cells[0].(platform.Fields)["at"] != float64(start) || cells[1].(platform.Fields)["value"] != float64(230) || cells[2].(platform.Fields)["phone"] != true {
		t.Fatal(cells)
	}
	if first["until"].(float64) > float64(start) {
		t.Fatal("stale appointment")
	}
	view(a, 429)
	b := issue("two", "Usage", "Water")
	view(a, 401)
	exec("INSERT INTO lifeos_app_lock(member,app,verifier) VALUES ('two','health','fixture')")
	exec("INSERT INTO lifeos_app_grant(session_key,member,app,expires) SELECT digest,member,'health',now()+interval '10 minutes' FROM sessions WHERE member='two'")
	do("Bearer two", "daily/widget", dailymodel.WidgetSelection{Cards: []string{"Water"}, Zone: "UTC"}, 403)
	hidden := view(b, 200)["cards"].([]any)
	if len(hidden) != 1 || hidden[0].(platform.Fields)["key"] != "Usage" {
		t.Fatal("PIN-protected source visible")
	}
	c := issue("two", "Focus", "Routine")
	exec("INSERT INTO lifeos_app_policy(app,member,enabled) VALUES ('mind','two',false)")
	if n := len(view(c, 200)["cards"].([]any)); n != 1 {
		t.Fatal("revoked Mind visible")
	}
	d := issue("two", "Routine")
	exec("INSERT INTO lifeos_app_lock(member,app,verifier) VALUES ('two','daily','fixture')")
	view(d, 403)
	exec("DELETE FROM lifeos_app_lock WHERE member='two' AND app='daily'")
	do("Bearer two", "daily/widget", platform.Fields{"cards": []string{}}, 200)
	view(d, 401)
	e := issue("two", "Routine")
	f := issue("one", "Water")
	exec("DELETE FROM sessions WHERE member='two'")
	view(e, 401)
	if view(f, 200)["cards"].([]any)[0].(platform.Fields)["value"] != float64(888) {
		t.Fatal("session mixup")
	}
	exec("UPDATE sessions SET expires=now()-interval '1 minute' WHERE member='one'")
	view(f, 401)
}
