package main

import (
	"bytes"
	"encoding/json"
	"image"
	"image/png"
	"net/http/httptest"
	"testing"
	"time"
)

func TestHealthReconciliation(t *testing.T) {
	day := time.Date(2026, 5, 5, 0, 0, 0, 0, time.UTC)
	row := func(name, mode string, x, y int, n float64) healthRow {
		return healthRow{Changed: day.Add(time.Duration(n) * time.Second), Entry: healthEntry{Type: name, Mode: mode, At: day.Add(time.Duration(x) * time.Hour), End: day.Add(time.Duration(y) * time.Hour), Value: n}}
	}
	list := []healthRow{row("steps", "sensor", 0, 24, 1200), row("steps", "sensor", 0, 24, 2400), row("steps", "interval", 5, 7, 500), row("steps", "adjustment", 10, 10, -50), row("sleep", "", -1, 6, 7), row("sleep", "", 4, 7, 3), row("workout", "", -1, 1, 0)}
	d := healthDays(list, day, 3)
	if d[2].Values["steps"] != 2650 || d[2].Values["sleep"] != 7 || d[1].Values["sleep"] != 1 || d[1].Values["exercise"] != 60 || len(d[0].Values) != 0 {
		t.Fatal(d)
	}
	list = append(list, row("steps", "override", 8, 8, 12))
	if healthDays(list, day, 1)[0].Values["steps"] != 12 {
		t.Fatal("full day override")
	}
	paris, _ := time.LoadLocation("Europe/Paris")
	shifted := healthDays(list[len(list)-2:len(list)-1], time.Date(2026, 5, 5, 0, 0, 0, 0, paris), 1)
	if shifted[0].Values["exercise"] != 120 {
		t.Fatal("travel day", shifted)
	}
}
func TestHealthMealReview(t *testing.T) {
	if len(foods()) != 7799 || len(findFoods("كشري")) == 0 || len(findFoods("koshary")) == 0 || len(findFoods("فول مدمس")) == 0 {
		t.Fatal("incomplete catalog")
	}
	p := ingredients("eg-koshari")
	if len(p) != 7 {
		t.Fatal("recipe missing")
	}
	d := time.Now().UTC().Truncate(time.Hour * 24)
	scale := func(n float64) float64 {
		return healthDays([]healthRow{{Entry: healthEntry{Type: "meal", At: d, Servings: n, Meal: p}}}, d, 1)[0].Values["kcal"]
	}
	if scale(1) < 100 || scale(2) < scale(1)*2-.02 || scale(2) > scale(1)*2+.02 {
		t.Fatal("recipe scaling")
	}
	t.Setenv("LIFEOS_SECURITY_KEY", randomID())
	db := financeTestDatabase(t)
	s := server{db: db, zone: time.UTC, passwordSlots: make(chan struct{}, 2)}
	api := s.handler()
	do := func(user, op string, data any, status int) fields {
		t.Helper()
		raw, ok := data.([]byte)
		if !ok {
			var e error
			raw, e = json.Marshal(data)
			if e != nil {
				t.Fatal(e)
			}
		}
		route := "/api/v1/health/" + op
		if op == "inbox" {
			route = "/api/v1/inbox"
		}
		r := httptest.NewRequest("POST", route, bytes.NewReader(raw))
		r.Header.Set("Authorization", "Bearer "+user)
		r.Header.Set("X-Ledger", "1")
		w := httptest.NewRecorder()
		api.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s want %d got %d %.120s", op, status, w.Code, w.Body.String())
		}
		var result fields
		if e := json.Unmarshal(w.Body.Bytes(), &result); e != nil {
			t.Fatal(e)
		}
		return result
	}
	snap := fields{"day": d.Format(time.DateOnly), "zone": "UTC", "days": 14}
	var pic bytes.Buffer
	if err := png.Encode(&pic, image.NewRGBA(image.Rect(0, 0, 16, 16))); err != nil {
		t.Fatal(err)
	}
	if len(do("one", "recognize", pic.Bytes(), 200)["signature"].([]any)) != 64 {
		t.Fatal("missing local recognition features")
	}
	if scan := do("one", "scan", pic.Bytes(), 200); len(scan["signature"].([]any)) != 64 || scan["candidates"] == nil {
		t.Fatal("photo scan fallback incomplete")
	}
	if len(do("one", "snapshot", snap, 200)["entries"].([]any)) != 0 {
		t.Fatal("photo saved implicitly")
	}
	v := healthEntry{Name: "Lunch", Type: "meal", Source: "manual", External: "meal-from-phone", Meal: p, Servings: 2, At: d, Zone: "UTC"}
	body := fields{"entry": v}
	do("one", "save", body, 400)
	body["review"] = true
	got := do("one", "save", body, 200)
	if do("one", "save", body, 200)["id"] != got["id"] {
		t.Fatal("offline retry added a duplicate")
	}
	v.Servings = 1
	body["entry"] = v
	do("one", "save", body, 409)
	body["version"] = got["version"]
	body["id"] = got["id"]
	do("one", "save", body, 200)
	steps := healthEntry{Source: "Health Connect", Type: "steps", Mode: "sensor", At: d, End: d.AddDate(0, 0, 1), Zone: "UTC", Value: 127}
	do("one", "save", fields{"entry": steps}, 400)
	do("one", "save", fields{"entry": steps, "confirm": true}, 200)
	steps.Value = 210
	do("one", "save", fields{"entry": steps, "confirm": true, "version": 1}, 200)
	data := do("one", "snapshot", snap, 200)
	if len(data["entries"].([]any)) != 2 {
		t.Fatal("duplicate entries")
	}
	if len(do("two", "snapshot", snap, 200)["entries"].([]any)) != 0 {
		t.Fatal("private health details")
	}
	steps.Source = "Phone sensor"
	do("one", "save", fields{"entry": steps}, 400)
	do("one", "save", fields{"entry": steps, "confirm": true}, 200)
	if len(do("one", "inbox", fields{}, 200)["items"].([]any)) != 0 {
		t.Fatal("step sync should be silent")
	}
	if _, err := db.Exec("INSERT INTO lifeos_notice(member,app,event,subject) VALUES('one','health','activity','legacy'),('one','health','daily-reminder','reminder')"); err != nil {
		t.Fatal(err)
	}
	list := do("one", "inbox", fields{}, 200)["items"].([]any)
	if len(list) != 1 || list[0].(fields)["app"] != "health" || list[0].(fields)["event"] != "daily-reminder" || len(do("two", "inbox", fields{}, 200)["items"].([]any)) != 0 {
		t.Fatal("notification deduplication or membership")
	}
	id := list[0].(fields)["id"]
	do("two", "inbox", fields{"action": "dismiss", "id": id}, 200)
	if do("one", "inbox", fields{"action": "read", "id": id}, 200)["items"].([]any)[0].(fields)["seen"] != true {
		t.Fatal("notice unread")
	}
	if len(do("one", "inbox", fields{"action": "dismiss", "id": id}, 200)["items"].([]any)) != 0 {
		t.Fatal("notice not dismissed")
	}
}
