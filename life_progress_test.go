package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/jpeg"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"
)

func TestLifeScoringReconcilesCorrections(t *testing.T) {
	today := "2026-12-27"
	log := lifeLog{Days: map[string]lifeScore{}, Goal: 4}
	goals := map[string]float64{"steps": 5000, "water": 2000, "protein": 60}
	data := []healthDay{{Day: today, Values: map[string]float64{"steps": 6000, "water": 3000, "meals": 3}}}
	for i := 0; i < 3; i++ {
		lifeScores("health", data, goals, &log, today)
		if n := log.Days[today].xp(); n != 100 {
			t.Fatalf("unexpected XP on sync %d: %d", i, n)
		}
	}
	data[0].Values["steps"] = 3500
	data[0].Values["protein"] = 70
	lifeScores("health", data, goals, &log, today)
	if n := log.Days[today].xp(); n != 90 {
		t.Fatalf("corrected XP %d", n)
	}
	data[0].Values = map[string]float64{}
	lifeScores("health", data, goals, &log, today)
	if len(log.Days) != 0 {
		t.Fatal("deleted data left awards behind")
	}
	log.Mode = "Vacation"
	log.Days[today] = lifeScore{Pause: true}
	lifeScores("health", data, goals, &log, lifeShift(today, 1))
	if log.Days[today].xp() != 0 {
		t.Fatal("vacation mistaken for planned recovery")
	}
}

func TestLifeChallengesRequireObservedDays(t *testing.T) {
	q := lifeQuest{Start: "2026-12-20", Metric: "screen", Outcome: "mood", Threshold: 120, Days: 7, Target: 3}
	days := []healthDay{
		{Day: "2026-12-19", Values: map[string]float64{"screen": 50}},
		{Day: "2026-12-20", Values: map[string]float64{"screen": 50, "mood": 4}},
		{Day: "2026-12-21", Values: map[string]float64{"mood": 5}},
		{Day: "2026-12-22", Values: map[string]float64{"screen": 150, "mood": 2}},
		{Day: "2026-12-23", Values: map[string]float64{"screen": 100}},
		{Day: "2026-12-24", Values: map[string]float64{"screen": 60, "mood": 3}},
	}
	n, tracked, a, b := lifeQuestInfo(q, days, "2026-12-24")
	if n != 2 || tracked != 3 || len(a) != 1 || a[0] != 4 || len(b) != 1 || b[0] != 2 {
		t.Fatal(n, tracked, a, b)
	}
}
func TestLifeTeamsAndBreaks(t *testing.T) {
	log := lifeLog{Team: "walk", Joined: "2026-12-14", Goal: 1, Days: map[string]lifeScore{
		"2026-12-07": {Bonus: 100, KM: 99},
		"2026-12-14": {Pause: true, KM: 1.25},
		"2026-12-21": {Bonus: 100, KM: 1.5},
	}}
	if s := lifeShare(log, "2026-12-25"); s.Amount != 2.75 {
		t.Fatal(s)
	}
	if _, _, _, weeks, _, _ := lifeSummary(log, "2026-12-25"); weeks != 2 {
		t.Fatal("unprotected streak", weeks)
	}
	log.Team = ""
	if s := lifeShare(log, "2026-12-25"); s.Amount != 0 {
		t.Fatal("opt-out left a contribution")
	}
	if n := lifeDistance([]routePoint{{At: 1, Lon: 179.99}, {At: 60001, Lon: -179.99}, {At: 60001 + 3600000, Lon: -179.98}}); n < 2.2 || n > 2.3 {
		t.Fatal(n)
	}
}

func TestLifeProgressPrivateTimeline(t *testing.T) {
	t.Setenv("LIFEOS_SECURITY_KEY", randomID())
	db := financeTestDatabase(t)
	s := server{db: db, zone: time.UTC, passwordSlots: make(chan struct{}, 2)}
	api := s.handler()
	post := func(user, app string, in lifeInput) fields {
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
		var v fields
		if err = json.Unmarshal(w.Body.Bytes(), &v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	for _, app := range []string{"health", "daily"} {
		post("one", app, lifeInput{Tab: "progress"})
		post("one", app, lifeInput{Tab: "profile"})
	}
	const date = "2025-03-14"
	seed := func(app, kind, id string, data any) {
		t.Helper()
		raw, err := json.Marshal(data)
		if err != nil {
			t.Fatal(err)
		}
		enc, err := appSeal(app, "one", "item/"+id+"/"+kind, raw, true)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = db.Exec("INSERT INTO lifeos_item(app,owner,id,kind,payload) VALUES ($1,'one',$2,$3,$4)", app, id, kind, enc); err != nil {
			t.Fatal(err)
		}
	}
	at := time.Date(2025, 3, 14, 14, 12, 0, 0, time.UTC)
	seed("music", "track", "track-a", musicTags{Title: "Private recording"})
	seed("health", "entry", "meal-a", healthEntry{Type: "meal", Name: "Private lunch", At: at})
	if _, err := db.Exec("INSERT INTO music_listens(member,item,seconds,at_time) VALUES ('one','track-a',30,$1),('one','track-a',30,$2)", at, at.Add(30*time.Second)); err != nil {
		t.Fatal(err)
	}
	wrapped := func(user string) fields { return post(user, "daily", lifeInput{Tab: "wrapped", Day: date}) }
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
	filtered := post("one", "daily", lifeInput{Tab: "wrapped", Day: date, Action: "hide", Value: "health"})
	if len(filtered["events"].([]any)) != 0 || len(filtered["months"].([]any)) != 0 {
		t.Fatal("hidden and PIN-protected sources leaked into history")
	}
	for i := 0; i < 2; i++ {
		instant := at.AddDate(0, 0, i).UnixMilli()
		key := instant / routeDay
		raw, err := json.Marshal([]routePoint{{At: instant, Lat: 30, Lon: 31}, {At: instant + 60000, Lat: 30.001, Lon: 31}})
		if err != nil {
			t.Fatal(err)
		}
		encrypted, err := appSeal("daily", "one", "route/"+strconv.FormatInt(key, 10), raw, true)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = db.Exec("INSERT INTO lifeos_route_day(member,day,payload) VALUES ('one',$1,$2)", key, encrypted); err != nil {
			t.Fatal(err)
		}
	}
	atlas := post("one", "daily", lifeInput{Day: date, Tab: "map"})
	if len(atlas["trips"].([]any)) != 2 || len(atlas["points"].([]any)) != 2 || atlas["travel"].(fields)["days"] != float64(2) {
		t.Fatal("Map did not separate current day and history")
	}
	other := post("two", "daily", lifeInput{Day: date, Tab: "map"})
	if len(other["trips"].([]any)) != 0 || other["points"] != nil {
		t.Fatal("Route history crossed member boundary")
	}
	hidden := post("one", "daily", lifeInput{Day: date, Tab: "map", Action: "hide", Value: "routes"})
	if len(hidden["trips"].([]any)) != 0 || hidden["points"] != nil {
		t.Fatal("Route history leaked while hidden")
	}
	var img bytes.Buffer
	if err := jpeg.Encode(&img, image.NewRGBA(image.Rect(0, 0, 30, 20)), nil); err != nil {
		t.Fatal(err)
	}
	if _, err := momentJPEG("not a photo"); err == nil {
		t.Fatal("bad image accepted")
	}
	post("one", "daily", lifeInput{Tab: "moments", Day: date, Action: "memory", Attachment: base64.StdEncoding.EncodeToString(img.Bytes())})
	post("one", "daily", lifeInput{Tab: "moments", Day: date, Action: "memory", Text: "private picnic"})
	for _, user := range []string{"one", "two"} {
		got := post(user, "daily", lifeInput{Tab: "moments", Day: date})
		if (got["photoData"] != nil) != (user == "one") {
			t.Fatal("attachment ownership or preservation error")
		}
		if (got["memory"].(fields)["Text"] == "private picnic") != (user == "one") {
			t.Fatal("wrong timeline")
		}
	}
	post("one", "daily", lifeInput{Tab: "moments", Day: date, Action: "memory", RemoveAttachment: true})
	again := post("one", "daily", lifeInput{Tab: "map", Day: date})
	if again["photoData"] != nil || again["memory"].(fields)["Text"] != "" {
		t.Fatal("memory not deleted")
	}
}
