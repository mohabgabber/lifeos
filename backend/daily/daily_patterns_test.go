package daily

import (
	dailymodel "lifeos/backend/daily/model"
	dailyrecords "lifeos/backend/daily/records"
	"lifeos/backend/internal/platform"
	"testing"
	"time"
)

func TestDailyPatternsReview(t *testing.T) {
	loc := time.FixedZone("Home", 2*3600)
	day := time.Date(2026, 12, 16, 0, 0, 0, 0, loc)
	settings := map[string]string{"weekend": "fri-sat"}
	var items []platform.AppItem
	var logs []dailyrecords.DailyRecord
	var focus dailymodel.FocusState
	add := func(v dailyrecords.DailyRecord) {
		items = append(items, platform.AppItem{Kind: v.Kind, Owned: true})
		logs = append(logs, v)
	}
	add(dailyrecords.DailyRecord{Kind: "preferences", Options: settings})
	add(dailyrecords.DailyRecord{Kind: "routine", Steps: []string{"Start"}})
	items[1].ID = "chosen"
	items[1].Version = 3
	for i := 1; i <= 14; i++ {
		d := day.AddDate(0, 0, -i)
		if d.Weekday() == time.Friday || d.Weekday() == time.Saturday {
			continue
		}
		at := d.Add(9 * time.Hour).UnixMilli()
		add(dailyrecords.DailyRecord{Kind: "work", Start: at + 3600000, End: at + 7200000})
		add(dailyrecords.DailyRecord{Kind: "work", Start: at, End: at + 360*60000})
		add(dailyrecords.DailyRecord{Kind: "completion", Source: "manual", Start: at - 7200000, End: at - 6600000, Options: map[string]string{"routine": "chosen", "planRevision": "3"}})
		items[len(items)-1].Parent = "proof"
		focus.History = append(focus.History, dailymodel.FocusRound{At: at + 25*60000, Minutes: 25})
	}
	detect := func() []dailymodel.DailyPattern { return dailyrecords.DailyPatterns(day, 30, items, logs, focus) }
	results := detect()
	if len(results) != 3 {
		t.Fatalf("expected all three cards, got %+v", results)
	}
	for i, k := range []string{"routine", "shift", "profile"} {
		p := results[i]
		hour := []int{7, 9, 9}[i]
		if p.Kind != k || p.Count != 10 || p.Days != 10 || p.Repeat != "weekdays" || p.From != "2026-11-18" || p.To != "2026-12-15" || p.Minutes != []int{10, 360, 25}[i] || p.Start != day.AddDate(0, 0, 1).Add(time.Duration(hour)*time.Hour).UnixMilli() {
			t.Fatalf("invalid proposal for %s: %+v", k, p)
		}
	}
	if results[0].Routine != "chosen" || results[0].Revision != 3 {
		t.Fatal("missing exact routine version")
	}
	for k, v := range map[string]string{"mode": "Passive", "patternDays": "14", "suggestSchedules": "no"} {
		settings[k] = v
		if len(detect()) != 0 {
			t.Errorf("%s ignored", k)
		}
		delete(settings, k)
	}
	logs[0].Steps = []string{"schedule-routine"}
	settings["dismiss/schedule-profile"] = "2026-12-16"
	if p := detect(); len(p) != 1 || p[0].Kind != "shift" {
		t.Errorf("preference controls: %+v", p)
	}
	logs[0].Steps = nil
	settings["dismiss/schedule-profile"] = "2026-12-15"
	items[1].Version++
	if p := detect(); len(p) != 2 || p[0].Kind != "shift" || p[1].Kind != "profile" {
		t.Errorf("stale version or old dismissal: %+v", p)
	}
	items[1].Version--
	for i, row := range items {
		if row.Kind == "completion" {
			items[i].Parent = ""
		}
	}
	if len(detect()) != 2 {
		t.Error("manual notes counted as routine runs")
	}
	at := results[1].Start
	add(dailyrecords.DailyRecord{Kind: "shift", Start: at - 86400000, End: at - 86400000 + 600000, Repeat: "daily", Zone: "UTC"})
	add(dailyrecords.DailyRecord{Kind: "profile", Start: at, End: at + 600000, Options: map[string]string{"focusWhen": "Scheduled"}})
	if p := detect(); len(p) != 0 {
		t.Fatalf("duplicate schedule: %+v", p)
	}
	logs[len(logs)-1].Start = at + 25*60000
	logs[len(logs)-1].End = at + 26*60000
	if p := detect(); len(p) != 1 || p[0].Kind != "profile" {
		t.Fatalf("adjacent schedule blocked: %+v", p)
	}
}

func TestDailyPatternsConsistency(t *testing.T) {
	day := time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC)
	var items []platform.AppItem
	var logs []dailyrecords.DailyRecord
	add := func(i, h int, owned bool) {
		at := day.AddDate(0, 0, -i).Add(time.Duration(h) * time.Hour).UnixMilli()
		items = append(items, platform.AppItem{Kind: "work", Owned: owned})
		logs = append(logs, dailyrecords.DailyRecord{Kind: "work", Start: at, End: at + 3600000})
	}
	detect := func() []dailymodel.DailyPattern {
		return dailyrecords.DailyPatterns(day, 30, items, logs, dailymodel.FocusState{})
	}
	for i := 1; i <= 14; i++ {
		add(i, 8, false)
		add(1, 8, true)
		add(i+28, 8, true)
	}
	if len(detect()) != 0 {
		t.Fatal("duplicates, unrelated or expired rows contributed")
	}
	for i := 2; i <= 10; i++ {
		add(i, 8, true)
	}
	for i := 11; i <= 14; i++ {
		add(i, 17, true)
	}
	if p := detect(); len(p) != 1 || p[0].Repeat != "daily" || p[0].Count != 10 || p[0].Days != 14 {
		t.Fatalf("expected a stable majority: %+v", p)
	}
	add(15, 17, true)
	if len(detect()) != 0 {
		t.Fatal("unstable majority")
	}
	logs = nil
	items = nil
	for i := 1; i <= 28; i++ {
		d := day.AddDate(0, 0, -i)
		if d.Weekday() == time.Saturday || d.Weekday() == time.Sunday {
			add(i, 10, true)
		}
	}
	if p := detect(); len(p) != 1 || p[0].Repeat != "weekends" || p[0].Start != day.AddDate(0, 0, 3).Add(10*time.Hour).UnixMilli() {
		t.Fatalf("weekend pattern: %+v", p)
	}
	if p := dailyrecords.DailyPatterns(day.AddDate(0, 0, 8), 30, items, logs, dailymodel.FocusState{}); len(p) > 0 {
		t.Fatal("stale pattern")
	}
}
