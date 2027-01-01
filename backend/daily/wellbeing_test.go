package daily

import (
	"image"
	"image/color"
	dailymodel "lifeos/backend/daily/model"
	dailyrecords "lifeos/backend/daily/records"
	healthmodel "lifeos/backend/health/model"
	"lifeos/backend/internal/platform"
	profileservice "lifeos/backend/profile/service"
	"strings"
	"testing"
	"time"
)

func TestPlannerLiveSet(t *testing.T) {
	now := time.Now().UTC().Add(-5 * time.Minute)
	p := healthmodel.HealthPlanner{}
	if _, err := p.Move(healthmodel.HealthPlanCommand{Op: "start", Name: "Training", Zone: "UTC"}, now); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Move(healthmodel.HealthPlanCommand{Op: "discard", ID: "another"}, now); err == nil {
		t.Fatal("stale workout discarded")
	}
	id := p.Workout.ID
	if _, err := p.Move(healthmodel.HealthPlanCommand{Op: "set", ID: id, Seconds: 30, Set: healthmodel.WorkoutSet{Exercise: "Bench", Reps: 10, Load: 20}}, now); err != nil || p.Workout.Rest != now.Add(30*time.Second).UnixMilli() {
		t.Fatal("rest", err)
	}
	entry, err := p.Move(healthmodel.HealthPlanCommand{Op: "finish", ID: id}, now.Add(time.Minute))
	if err != nil || entry == nil || p.Workout != nil || len(entry.Sets) != 1 {
		t.Fatal("finish", err)
	}
}

func TestCoachBudgetAndEstimates(t *testing.T) {
	if dailymodel.CoachAllowed(9500, 0, 1, false) || dailymodel.CoachAllowed(7000, 1200, 1, true) || dailymodel.CoachAllowed(8500, 0, 1, true) || dailymodel.CoachAllowed(4500, 4500, 1, false) || !dailymodel.CoachAllowed(8500, 0, 10, false) {
		t.Fatal("reservation limits")
	}
	if len(dailyrecords.ParseMealEstimate(`[{"name":"Apple","grams":125,"kcal":52,"carbs":14}]`)) != 1 || len(dailyrecords.ParseMealEstimate(`[{"name":"Apple","grams":125,"carbs":122}]`)) != 0 {
		t.Fatal("bad estimate filtering")
	}
	days := make([]healthmodel.HealthDay, 8)
	for _, i := range []int{1, 2, 4} {
		days[i].Values = map[string]float64{"sleep": 7}
	}
	stats, tips := dailyrecords.CoachStats("health", days, map[string]string{"sleep": "8"})
	if stats["sleep"].(platform.Fields)["observed"] != 3 || len(tips) == 0 || !strings.Contains(tips[0], "3.0 h") {
		t.Fatal("missing sleep must not be treated as zero", tips)
	}
}

func TestDailyRouteHistory(t *testing.T) {
	now := time.Now()
	old := dailymodel.RoutePoint{At: now.Add(-730 * 24 * time.Hour).UnixMilli(), Lat: 25, Lon: 30}
	updated := old
	updated.Lat = 26
	points, err := dailymodel.MergeTrail([]dailymodel.RoutePoint{old}, []dailymodel.RoutePoint{{At: now.UnixMilli()}, updated}, now)
	if err != nil || len(points) != 2 || points[0] != updated {
		t.Fatal("expired or duplicated historical point", err)
	}
	if _, err = dailymodel.MergeTrail(nil, []dailymodel.RoutePoint{{At: now.UnixMilli(), Lat: 100}}, now); err == nil {
		t.Fatal("invalid latitude")
	}
}

func TestLayoutSnapshotPrivacy(t *testing.T) {
	x := profileservice.SnapshotPreferences(profileservice.Preferences{Theme: "light", Bio: "private", OfflineMB: 192})
	if x["bio"] != nil || x["offlineMB"] != nil || x["theme"] != "light" {
		t.Fatal("snapshot fields")
	}
}

func TestCoachMeaningfulChanges(t *testing.T) {
	d := healthmodel.HealthDay{Day: "2026-12-24", Values: map[string]float64{"steps": 5000, "focus": 19}}
	if dailyrecords.CoachEvent("daily", d) != "" || dailyrecords.CoachEvent("health", d) != "" {
		t.Fatal("routine readings")
	}
	d.Values["sleep"] = 7
	d.Values["focus"] = 25
	if dailyrecords.CoachEvent("health", d) == "" || dailyrecords.CoachEvent("daily", d) == "" {
		t.Fatal("missing briefing")
	}
}

func TestWellbeingComparisons(t *testing.T) {
	var days []healthmodel.HealthDay
	start := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := 0; i < 36; i++ {
		v := 7.
		if i >= 28 {
			v = 8
		}
		if i == 19 {
			v = 16
		}
		d := healthmodel.HealthDay{Day: start.AddDate(0, 0, i).Format(time.DateOnly), Values: map[string]float64{"sleep": v}}
		if i == 30 {
			d.Values = nil
		}
		days = append(days, d)
	}
	p := map[string]string{"experiment": "Earlier lights out", "duration": "7", "start": days[28].Day}
	lines := strings.Join(dailyrecords.CoachPatterns("health", days, p), " ")
	if !strings.Contains(lines, "6 of 7 comparable days") || !strings.Contains(lines, "7.0 → 8.0") || !strings.Contains(lines, "forecast error") {
		t.Fatal(lines)
	}
	p["hide"] = "lights out"
	if len(dailymodel.FilterCoachAdvice([]string{"Try Lights Out", "Other"}, p, time.Now())) != 1 {
		t.Fatal("muting")
	}
	p["resumeTips"] = time.Now().UTC().Add(time.Hour).Format(time.RFC3339)
	if len(dailymodel.FilterCoachAdvice([]string{"Other"}, p, time.Now())) != 0 {
		t.Fatal("snooze")
	}
}

func TestAgendaSkipsClashesAndRequiresProposalIdentity(t *testing.T) {
	day := time.Date(2030, 1, 2, 0, 0, 0, 0, time.UTC)
	items := []platform.AppItem{{Owned: true}, {Owned: true}}
	records := []dailyrecords.DailyRecord{{Kind: "task", Title: "Fix calendar", Priority: "High"}, {Kind: "event", Title: "Project work", Start: day.Add(9 * time.Hour).UnixMilli(), End: day.Add(10 * time.Hour).UnixMilli()}}
	choice := dailymodel.DayChoice{From: 9, To: 11, Buffer: 10, Minutes: 25}
	suggestions, _ := dailyrecords.AllocateBlocks(day, day, choice, items, records, "Normal")
	if len(suggestions) != 1 || suggestions[0].Start != day.Add(10*time.Hour+10*time.Minute).UnixMilli() || !dailymodel.DailyKey.MatchString("agenda/"+suggestions[0].Key) {
		t.Fatal(suggestions)
	}
	records[1].End += 60000
	next, _ := dailyrecords.AllocateBlocks(day, day, choice, items, records, "Normal")
	if len(next) != 1 || next[0].Key == suggestions[0].Key {
		t.Fatal("stale preview would apply")
	}
}

func TestWorkoutOverlapAndRecovery(t *testing.T) {
	d := time.Date(2026, 11, 4, 0, 0, 0, 0, time.UTC)
	start := d.Add(9 * time.Hour)
	rows := []healthmodel.HealthRow{{Entry: healthmodel.HealthEntry{Name: "Strength", Type: "workout", At: start, End: start.Add(time.Hour), Sets: []healthmodel.WorkoutSet{{Exercise: "Press", Reps: 7}}}}}
	visits := []dailyrecords.DailyRecord{{Kind: "activity", Category: "Exercise", Start: start.Add(2 * time.Minute).UnixMilli(), End: start.Add(time.Hour).UnixMilli(), Values: map[string]float64{"BPM 120": 4, "Recovery bpm": 12}}}
	sessions := dailyrecords.SensorWindows(visits, rows, d, nil)
	if len(sessions) != 1 || sessions[0]["sets"] != 1 || len(sessions[0]["metrics"].([]string)) != 2 {
		t.Fatal(sessions)
	}
	report := dailyrecords.DailyReport(d, 1, visits, rows, nil, dailymodel.FocusState{}, nil, nil)
	if n := report["days"].([]dailymodel.DailyDay)[0].Values["exercise"]; n != 60 {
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
		width := healthmodel.MealWidths[d-'0']
		for j := range width {
			index := j
			if i < 6 && healthmodel.MealParity[4][i] == 'G' {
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
	if barcode := healthmodel.MealBarcode(img); barcode != code {
		t.Fatalf("want %s, got %s", code, barcode)
	}
	bars[5]++
	if healthmodel.MealCode(bars, 6) != "" {
		t.Fatal("bad widths accepted")
	}
}

func TestCoachAcceptAndReset(t *testing.T) {
	profile := map[string]string{"response/focus": "Dismiss · 2026-01-01", "focus": "20"}
	advice, _ := dailymodel.RankedCoachAdvice([]string{"More focus"}, profile, nil, time.Now())
	if len(advice) > 0 {
		t.Fatal(advice)
	}
	entries := make([]healthmodel.HealthDay, 15)
	for i := range entries {
		entries[i].Values = map[string]float64{"focus": 39}
	}
	if dailyrecords.GoalProposal("daily", entries, profile)["value"] != "25" || profile["focus"] != "20" {
		t.Fatal("goal must stay unchanged until accepted")
	}
}

func TestLocalBriefIncludesToday(t *testing.T) {
	days := []healthmodel.HealthDay{{Values: map[string]float64{"focus": 45, "steps": 3560}}}
	if v := dailyrecords.LocalBrief("daily", days, nil); !strings.Contains(v, "45 min focused") || strings.Contains(v, "steps") {
		t.Fatal(v)
	}
	if v := dailyrecords.LocalBrief("health", days, nil); !strings.Contains(v, "3560 steps") || strings.Contains(v, "focus") {
		t.Fatal(v)
	}
	if dailyrecords.LocalBrief("daily", nil, nil) == "" {
		t.Fatal("empty local briefing")
	}
}
