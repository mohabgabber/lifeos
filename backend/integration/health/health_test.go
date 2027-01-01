package health

import (
	"bytes"
	"encoding/json"
	"image"
	"image/png"
	"lifeos/backend"
	healthmodel "lifeos/backend/health/model"
	integrationfixtures "lifeos/backend/integration/fixtures"
	"lifeos/backend/internal/platform"
	"net/http/httptest"
	"testing"
	"time"
)

func TestHealthMealReview(t *testing.T) {
	if len(healthmodel.Foods()) != 7799 || len(healthmodel.FindFoods("كشري")) == 0 || len(healthmodel.FindFoods("koshary")) == 0 || len(healthmodel.FindFoods("فول مدمس")) == 0 {
		t.Fatal("incomplete catalog")
	}
	p := healthmodel.Ingredients("eg-koshari")
	if len(p) != 7 {
		t.Fatal("recipe missing")
	}
	d := time.Now().UTC().Truncate(time.Hour * 24)
	scale := func(n float64) float64 {
		return healthmodel.HealthDays([]healthmodel.HealthRow{{Entry: healthmodel.HealthEntry{Type: "meal", At: d, Servings: n, Meal: p}}}, d, 1)[0].Values["kcal"]
	}
	if scale(1) < 100 || scale(2) < scale(1)*2-.02 || scale(2) > scale(1)*2+.02 {
		t.Fatal("recipe scaling")
	}
	t.Setenv("LIFEOS_SECURITY_KEY", platform.RandomID())
	db := integrationfixtures.FinanceTestDatabase(t)
	s := platform.Server{Db: db, Zone: time.UTC, PasswordSlots: make(chan struct{}, 2)}
	api := backend.Handler(&s)
	do := func(user, op string, data any, status int) platform.Fields {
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
		var result platform.Fields
		if e := json.Unmarshal(w.Body.Bytes(), &result); e != nil {
			t.Fatal(e)
		}
		return result
	}
	snap := platform.Fields{"day": d.Format(time.DateOnly), "zone": "UTC", "days": 14}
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
	v := healthmodel.HealthEntry{Name: "Lunch", Type: "meal", Source: "manual", External: "meal-from-phone", Meal: p, Servings: 2, At: d, Zone: "UTC"}
	body := platform.Fields{"entry": v}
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
	steps := healthmodel.HealthEntry{Source: "Health Connect", Type: "steps", Mode: "sensor", At: d, End: d.AddDate(0, 0, 1), Zone: "UTC", Value: 127}
	do("one", "save", platform.Fields{"entry": steps}, 400)
	do("one", "save", platform.Fields{"entry": steps, "confirm": true}, 200)
	steps.Value = 210
	do("one", "save", platform.Fields{"entry": steps, "confirm": true, "version": 1}, 200)
	data := do("one", "snapshot", snap, 200)
	if len(data["entries"].([]any)) != 2 {
		t.Fatal("duplicate entries")
	}
	if len(do("two", "snapshot", snap, 200)["entries"].([]any)) != 0 {
		t.Fatal("private health details")
	}
	steps.Source = "Phone sensor"
	do("one", "save", platform.Fields{"entry": steps}, 400)
	do("one", "save", platform.Fields{"entry": steps, "confirm": true}, 200)
	if len(do("one", "inbox", platform.Fields{}, 200)["items"].([]any)) != 0 {
		t.Fatal("step sync should be silent")
	}
	if _, err := db.Exec("INSERT INTO lifeos_notice(member,app,event,subject) VALUES('one','health','activity','legacy'),('one','health','daily-reminder','reminder')"); err != nil {
		t.Fatal(err)
	}
	list := do("one", "inbox", platform.Fields{}, 200)["items"].([]any)
	if len(list) != 1 || list[0].(platform.Fields)["app"] != "health" || list[0].(platform.Fields)["event"] != "daily-reminder" || len(do("two", "inbox", platform.Fields{}, 200)["items"].([]any)) != 0 {
		t.Fatal("notification deduplication or membership")
	}
	id := list[0].(platform.Fields)["id"]
	do("two", "inbox", platform.Fields{"action": "dismiss", "id": id}, 200)
	if do("one", "inbox", platform.Fields{"action": "read", "id": id}, 200)["items"].([]any)[0].(platform.Fields)["seen"] != true {
		t.Fatal("notice unread")
	}
	if len(do("one", "inbox", platform.Fields{"action": "dismiss", "id": id}, 200)["items"].([]any)) != 0 {
		t.Fatal("notice not dismissed")
	}
}
