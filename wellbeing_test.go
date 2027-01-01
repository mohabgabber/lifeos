package main

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestPlannerLiveSet(t *testing.T) {
	now := time.Now().UTC().Add(-5 * time.Minute)
	p := healthPlanner{}
	if _, err := p.move(healthPlanCommand{Op: "start", Name: "Training", Zone: "UTC"}, now); err != nil {
		t.Fatal(err)
	}
	if _, err := p.move(healthPlanCommand{Op: "discard", ID: "another"}, now); err == nil {
		t.Fatal("stale workout discarded")
	}
	id := p.Workout.ID
	if _, err := p.move(healthPlanCommand{Op: "set", ID: id, Seconds: 30, Set: workoutSet{Exercise: "Bench", Reps: 10, Load: 20}}, now); err != nil || p.Workout.Rest != now.Add(30*time.Second).UnixMilli() {
		t.Fatal("rest", err)
	}
	entry, err := p.move(healthPlanCommand{Op: "finish", ID: id}, now.Add(time.Minute))
	if err != nil || entry == nil || p.Workout != nil || len(entry.Sets) != 1 {
		t.Fatal("finish", err)
	}
}
func TestCoachBudgetAndEstimates(t *testing.T) {
	if coachAllowed(9500, 0, 1, false) || coachAllowed(7000, 1200, 1, true) || coachAllowed(8500, 0, 1, true) || coachAllowed(4500, 4500, 1, false) || !coachAllowed(8500, 0, 10, false) {
		t.Fatal("reservation limits")
	}
	if len(parseMealEstimate(`[{"name":"Apple","grams":125,"kcal":52,"carbs":14}]`)) != 1 || len(parseMealEstimate(`[{"name":"Apple","grams":125,"carbs":122}]`)) != 0 {
		t.Fatal("bad estimate filtering")
	}
	days := make([]healthDay, 8)
	for _, i := range []int{1, 2, 4} {
		days[i].Values = map[string]float64{"sleep": 7}
	}
	stats, tips := coachStats("health", days, map[string]string{"sleep": "8"})
	if stats["sleep"].(fields)["observed"] != 3 || len(tips) == 0 || !strings.Contains(tips[0], "3.0 h") {
		t.Fatal("missing sleep must not be treated as zero", tips)
	}
}
func TestDailyRouteHistory(t *testing.T) {
	now := time.Now()
	old := routePoint{At: now.Add(-730 * 24 * time.Hour).UnixMilli(), Lat: 25, Lon: 30}
	updated := old
	updated.Lat = 26
	points, err := mergeTrail([]routePoint{old}, []routePoint{{At: now.UnixMilli()}, updated}, now)
	if err != nil || len(points) != 2 || points[0] != updated {
		t.Fatal("expired or duplicated historical point", err)
	}
	if _, err = mergeTrail(nil, []routePoint{{At: now.UnixMilli(), Lat: 100}}, now); err == nil {
		t.Fatal("invalid latitude")
	}
}
func TestLayoutSnapshotPrivacy(t *testing.T) {
	x := snapshotPreferences(preferences{Theme: "light", Bio: "private", OfflineMB: 192})
	if x["bio"] != nil || x["offlineMB"] != nil || x["theme"] != "light" {
		t.Fatal("snapshot fields")
	}
}

func TestPrivateRouteAccess(t *testing.T) {
	t.Setenv("LIFEOS_SECURITY_KEY", randomID())
	db := financeTestDatabase(t)
	s := server{db: db, zone: time.UTC}
	h := s.handler()
	do := func(auth, path string, data fields, status int) fields {
		t.Helper()
		raw, e := json.Marshal(data)
		if e != nil {
			t.Fatal(e)
		}
		r := httptest.NewRequest("POST", "/api/v1/daily/"+path, bytes.NewReader(raw))
		r.Header.Set("Authorization", auth)
		r.Header.Set("X-Ledger", "1")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("expected %d, got %d for %s", status, w.Code, path)
		}
		var out fields
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return out
	}
	const owner = "Bearer one"
	grant := do(owner, "journey", fields{"op": "grant"}, 200)
	ticket := "Route " + grant["ticket"].(string)
	start := time.Now().UTC().Add(-500 * 24 * time.Hour).Truncate(24 * time.Hour).UnixMilli()
	data := fields{"points": []routePoint{{At: start + routeDay - 10, Lat: 31.123456}, {At: start + routeDay + 10, Lat: 31.234567}}}
	do(ticket, "route-import", data, 200)
	do(ticket, "route-import", data, 200)
	day := fields{"op": "read", "start": start + 123, "end": start + routeDay + 123}
	if len(do(owner, "journey", day, 200)["points"].([]any)) != 2 {
		t.Fatal("missing points crossing UTC midnight")
	}
	if len(do("Bearer two", "journey", day, 200)["points"].([]any)) != 0 {
		t.Fatal("other user saw coordinates")
	}
	for i := 2; i < 33; i++ {
		do(ticket, "route-import", fields{"points": []routePoint{{At: start + int64(i)*routeDay + 1, Lat: 1}}}, 200)
	}
	view := fields{"op": "history"}
	page := do(owner, "journey", view, 200)
	pts := page["points"].([]any)
	if len(pts) != 31 || pts[0].(map[string]any)["at"].(float64) != float64(start+2*routeDay+1) {
		t.Fatal("bad first page")
	}
	if len(do("Bearer two", "journey", view, 200)["points"].([]any)) != 0 {
		t.Fatal("other user saw route history")
	}
	view["end"] = page["next"]
	tail := do(owner, "journey", view, 200)
	if len(tail["points"].([]any)) != 2 || tail["next"] != float64(0) {
		t.Fatal("route cursor skipped or repeated points")
	}
	do(ticket, "journey", view, 401)
	do(ticket, "journey", day, 401)
	do(owner, "journey", fields{"op": "clear"}, 200)
	do(ticket, "route-import", data, 401)
	if do(owner, "journey", fields{"op": "grant"}, 200)["paused"] != true {
		t.Fatal("cleared locations must not return from background")
	}
	if len(do(owner, "journey", day, 200)["points"].([]any)) != 0 {
		t.Fatal("deleted route")
	}
}

func TestCoachMeaningfulChanges(t *testing.T) {
	d := healthDay{Day: "2026-12-24", Values: map[string]float64{"steps": 5000, "focus": 19}}
	if coachEvent("daily", d) != "" || coachEvent("health", d) != "" {
		t.Fatal("routine readings")
	}
	d.Values["sleep"] = 7
	d.Values["focus"] = 25
	if coachEvent("health", d) == "" || coachEvent("daily", d) == "" {
		t.Fatal("missing briefing")
	}
}

func TestWellbeingComparisons(t *testing.T) {
	var days []healthDay
	start := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := 0; i < 36; i++ {
		v := 7.
		if i >= 28 {
			v = 8
		}
		if i == 19 {
			v = 16
		}
		d := healthDay{Day: start.AddDate(0, 0, i).Format(time.DateOnly), Values: map[string]float64{"sleep": v}}
		if i == 30 {
			d.Values = nil
		}
		days = append(days, d)
	}
	p := map[string]string{"experiment": "Earlier lights out", "duration": "7", "start": days[28].Day}
	lines := strings.Join(coachPatterns("health", days, p), " ")
	if !strings.Contains(lines, "6 of 7 comparable days") || !strings.Contains(lines, "7.0 → 8.0") || !strings.Contains(lines, "forecast error") {
		t.Fatal(lines)
	}
	p["hide"] = "lights out"
	if len(filterCoachAdvice([]string{"Try Lights Out", "Other"}, p, time.Now())) != 1 {
		t.Fatal("muting")
	}
	p["resumeTips"] = time.Now().UTC().Add(time.Hour).Format(time.RFC3339)
	if len(filterCoachAdvice([]string{"Other"}, p, time.Now())) != 0 {
		t.Fatal("snooze")
	}
}

func TestAgendaSkipsClashesAndRequiresProposalIdentity(t *testing.T) {
	day := time.Date(2030, 1, 2, 0, 0, 0, 0, time.UTC)
	items := []appItem{{Owned: true}, {Owned: true}}
	records := []dailyRecord{{Kind: "task", Title: "Fix calendar", Priority: "High"}, {Kind: "event", Title: "Project work", Start: day.Add(9 * time.Hour).UnixMilli(), End: day.Add(10 * time.Hour).UnixMilli()}}
	choice := dayChoice{From: 9, To: 11, Buffer: 10, Minutes: 25}
	suggestions, _ := allocateBlocks(day, day, choice, items, records, "Normal")
	if len(suggestions) != 1 || suggestions[0].Start != day.Add(10*time.Hour+10*time.Minute).UnixMilli() || !dailyKey.MatchString("agenda/"+suggestions[0].Key) {
		t.Fatal(suggestions)
	}
	records[1].End += 60000
	next, _ := allocateBlocks(day, day, choice, items, records, "Normal")
	if len(next) != 1 || next[0].Key == suggestions[0].Key {
		t.Fatal("stale preview would apply")
	}
}
func TestWorkoutOverlapAndRecovery(t *testing.T) {
	d := time.Date(2026, 11, 4, 0, 0, 0, 0, time.UTC)
	start := d.Add(9 * time.Hour)
	rows := []healthRow{{Entry: healthEntry{Name: "Strength", Type: "workout", At: start, End: start.Add(time.Hour), Sets: []workoutSet{{Exercise: "Press", Reps: 7}}}}}
	visits := []dailyRecord{{Kind: "activity", Category: "Exercise", Start: start.Add(2 * time.Minute).UnixMilli(), End: start.Add(time.Hour).UnixMilli(), Values: map[string]float64{"BPM 120": 4, "Recovery bpm": 12}}}
	sessions := sensorWindows(visits, rows, d, nil)
	if len(sessions) != 1 || sessions[0]["sets"] != 1 || len(sessions[0]["metrics"].([]string)) != 2 {
		t.Fatal(sessions)
	}
	report := dailyReport(d, 1, visits, rows, nil, focusState{}, nil, nil)
	if n := report["days"].([]dailyDay)[0].Values["exercise"]; n != 60 {
		t.Fatal("overlap counted twice", n)
	}
}
func TestFoodBarcode(t *testing.T) {
	code := "4006381333931"
	bars := []int{1, 1, 1}
	for i, d := range code[1:] {
		if i == 6 {
			bars = append(bars, 1, 1, 1, 1, 1)
		}
		width := mealWidths[d-'0']
		for j := range width {
			index := j
			if i < 6 && mealParity[4][i] == 'G' {
				index = 3 - j
			}
			bars = append(bars, int(width[index]-'0'))
		}
	}
	bars = append(bars, 1, 1, 1)
	img := image.NewGray(image.Rect(0, 0, 256, 70))
	for i := range img.Pix {
		img.Pix[i] = 255
	}
	pos := 15
	for i, n := range bars {
		if i%2 == 0 {
			for x := pos; x < pos+2*n; x++ {
				for y := 0; y < 70; y++ {
					img.SetGray(x, y, color.Gray{Y: 0})
				}
			}
		}
		pos += 2 * n
	}
	if barcode := mealBarcode(img); barcode != code {
		t.Fatalf("want %s, got %s", code, barcode)
	}
	bars[5]++
	if mealCode(bars, 6) != "" {
		t.Fatal("bad widths accepted")
	}
}
func TestCoachAcceptAndReset(t *testing.T) {
	profile := map[string]string{"response/focus": "Dismiss · 2026-01-01", "focus": "20"}
	advice, _ := rankedCoachAdvice([]string{"More focus"}, profile, nil, time.Now())
	if len(advice) > 0 {
		t.Fatal(advice)
	}
	entries := make([]healthDay, 15)
	for i := range entries {
		entries[i].Values = map[string]float64{"focus": 39}
	}
	if goalProposal("daily", entries, profile)["value"] != "25" || profile["focus"] != "20" {
		t.Fatal("goal must stay unchanged until accepted")
	}
}

func TestLocalBriefIncludesToday(t *testing.T) {
	days := []healthDay{{Values: map[string]float64{"focus": 45, "steps": 3560}}}
	if v := localBrief("daily", days, nil); !strings.Contains(v, "45 min focused") || strings.Contains(v, "steps") {
		t.Fatal(v)
	}
	if v := localBrief("health", days, nil); !strings.Contains(v, "3560 steps") || strings.Contains(v, "focus") {
		t.Fatal(v)
	}
	if localBrief("daily", nil, nil) == "" {
		t.Fatal("empty local briefing")
	}
}
