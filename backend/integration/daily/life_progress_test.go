package daily

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/jpeg"
	"lifeos/backend"
	dailymodel "lifeos/backend/daily/model"
	healthmodel "lifeos/backend/health/model"
	integrationfixtures "lifeos/backend/integration/fixtures"
	"lifeos/backend/internal/platform"
	musicmodel "lifeos/backend/music/model"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"
)

func TestLifeProgressPrivateTimeline(t *testing.T) {
	t.Setenv("LIFEOS_SECURITY_KEY", platform.RandomID())
	db := integrationfixtures.FinanceTestDatabase(t)
	s := platform.Server{Db: db, Zone: time.UTC, PasswordSlots: make(chan struct{}, 2)}
	api := backend.Handler(&s)
	post := func(user, app string, in dailymodel.LifeInput) platform.Fields {
		t.Helper()
		in.Zone = "UTC"
		b, err := json.Marshal(in)
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest("POST", "/api/v1/"+app+"/life-progress", bytes.NewReader(b))
		r.Header.Set("Authorization", "Bearer "+user)
		r.Header.Set("X-Ledger", "1")
		w := httptest.NewRecorder()
		api.ServeHTTP(w, r)
		if w.Code != 200 {
			t.Fatalf("%s %s %d %s", user, app, w.Code, w.Body.String())
		}
		var v platform.Fields
		if err = json.Unmarshal(w.Body.Bytes(), &v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	for _, app := range []string{"health", "daily"} {
		post("one", app, dailymodel.LifeInput{Tab: "progress"})
		post("one", app, dailymodel.LifeInput{Tab: "profile"})
	}
	const date = "2025-03-14"
	seed := func(app, kind, id string, data any) {
		t.Helper()
		raw, err := json.Marshal(data)
		if err != nil {
			t.Fatal(err)
		}
		enc, err := platform.AppSeal(app, "one", "item/"+id+"/"+kind, raw, true)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = db.Exec("INSERT INTO lifeos_item(app,owner,id,kind,payload) VALUES ($1,'one',$2,$3,$4)", app, id, kind, enc); err != nil {
			t.Fatal(err)
		}
	}
	at := time.Date(2025, 3, 14, 14, 12, 0, 0, time.UTC)
	seed("music", "track", "track-a", musicmodel.MusicTags{Title: "Private recording"})
	seed("health", "entry", "meal-a", healthmodel.HealthEntry{Type: "meal", Name: "Private lunch", At: at})
	if _, err := db.Exec("INSERT INTO music_listens(member,item,seconds,at_time) VALUES ('one','track-a',30,$1),('one','track-a',30,$2)", at, at.Add(30*time.Second)); err != nil {
		t.Fatal(err)
	}
	wrapped := func(user string) platform.Fields {
		return post(user, "daily", dailymodel.LifeInput{Tab: "wrapped", Day: date})
	}
	result := wrapped("one")
	if result["days"] != float64(1) || len(result["metrics"].([]any)) != 2 || len(result["events"].([]any)) != 2 {
		t.Fatalf("Mismatched date and annual coverage %v", result)
	}
	if v := wrapped("two"); v["days"] != float64(0) || len(v["events"].([]any)) > 0 {
		t.Fatal("private history crossed accounts")
	}
	if _, err := db.Exec("INSERT INTO lifeos_app_lock(member,app,verifier) VALUES ('one','music','-')"); err != nil {
		t.Fatal(err)
	}
	filtered := post("one", "daily", dailymodel.LifeInput{Tab: "wrapped", Day: date, Action: "hide", Value: "health"})
	if len(filtered["events"].([]any)) != 0 || len(filtered["months"].([]any)) != 0 {
		t.Fatal("hidden and PIN-protected sources leaked into history")
	}
	for i := 0; i < 2; i++ {
		instant := at.AddDate(0, 0, i).UnixMilli()
		key := instant / dailymodel.RouteDay
		raw, err := json.Marshal([]dailymodel.RoutePoint{{At: instant, Lat: 30, Lon: 31}, {At: instant + 60000, Lat: 30.001, Lon: 31}})
		if err != nil {
			t.Fatal(err)
		}
		encrypted, err := platform.AppSeal("daily", "one", "route/"+strconv.FormatInt(key, 10), raw, true)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = db.Exec("INSERT INTO lifeos_route_day(member,day,payload) VALUES ('one',$1,$2)", key, encrypted); err != nil {
			t.Fatal(err)
		}
	}
	atlas := post("one", "daily", dailymodel.LifeInput{Day: date, Tab: "map"})
	if len(atlas["trips"].([]any)) != 2 || len(atlas["points"].([]any)) != 2 || atlas["travel"].(platform.Fields)["days"] != float64(2) {
		t.Fatal("Map did not separate current day and history")
	}
	other := post("two", "daily", dailymodel.LifeInput{Day: date, Tab: "map"})
	if len(other["trips"].([]any)) != 0 || other["points"] != nil {
		t.Fatal("Route history crossed member boundary")
	}
	hidden := post("one", "daily", dailymodel.LifeInput{Day: date, Tab: "map", Action: "hide", Value: "routes"})
	if len(hidden["trips"].([]any)) != 0 || hidden["points"] != nil {
		t.Fatal("Route history leaked while hidden")
	}
	var img bytes.Buffer
	if err := jpeg.Encode(&img, image.NewRGBA(image.Rect(0, 0, 30, 20)), nil); err != nil {
		t.Fatal(err)
	}
	if _, err := dailymodel.MomentJPEG("not a photo"); err == nil {
		t.Fatal("bad image accepted")
	}
	post("one", "daily", dailymodel.LifeInput{Tab: "moments", Day: date, Action: "memory", Attachment: base64.StdEncoding.EncodeToString(img.Bytes())})
	post("one", "daily", dailymodel.LifeInput{Tab: "moments", Day: date, Action: "memory", Text: "private picnic"})
	for _, user := range []string{"one", "two"} {
		got := post(user, "daily", dailymodel.LifeInput{Tab: "moments", Day: date})
		if (got["photoData"] != nil) != (user == "one") {
			t.Fatal("attachment ownership or preservation error")
		}
		if (got["memory"].(platform.Fields)["Text"] == "private picnic") != (user == "one") {
			t.Fatal("wrong timeline")
		}
	}
	post("one", "daily", dailymodel.LifeInput{Tab: "moments", Day: date, Action: "memory", RemoveAttachment: true})
	again := post("one", "daily", dailymodel.LifeInput{Tab: "map", Day: date})
	if again["photoData"] != nil || again["memory"].(platform.Fields)["Text"] != "" {
		t.Fatal("memory not deleted")
	}
}
