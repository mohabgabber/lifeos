package main

import (
	"testing"
	"time"
)

func TestDailyUsageComparison(t *testing.T) {
	date := time.Date(2026, 12, 16, 0, 0, 0, 0, time.FixedZone("local", 2*3600))
	var items []appItem
	var records []dailyRecord
	add := func(id string, edited int, r dailyRecord) {
		items = append(items, appItem{ID: id, Kind: r.Kind, Changed: date.Add(time.Duration(edited) * time.Hour), Owned: true})
		records = append(records, r)
	}
	const pkg = "example.reader"
	add("prefs", 1, dailyRecord{Kind: "preferences"})
	add("current", 2, dailyRecord{Kind: "budget", Title: pkg, Value: 30})
	add("older", 1, dailyRecord{Kind: "budget", Title: pkg, Value: 90})
	add("ignored", 3, dailyRecord{Kind: "budget", Title: pkg, Value: 4})
	items[len(items)-1].Owned = false
	add("cat", 2, dailyRecord{Kind: "classification", Title: pkg, Category: "Reading"})
	add("old", 1, dailyRecord{Kind: "classification", Title: pkg, Category: "Old"})
	add("other", 1, dailyRecord{Kind: "budget", Title: "unknown", Value: 30})
	for age := 0; age <= 14; age++ {
		start := date.AddDate(0, 0, -age).UnixMilli()
		value := 20.0
		if age <= 7 {
			value = 50
		}
		if age == 0 {
			value = 75
		}
		stats := map[string]float64{"app:" + pkg: value, "launch:" + pkg: 2}
		if age == 4 || age == 12 {
			stats = map[string]float64{}
		}
		add("", 1, dailyRecord{Kind: "usage", Source: "Android", Start: start, End: start + 7200000, Value: 85, Values: stats})
		add("", 1, dailyRecord{Kind: "usage", Source: "Android", Start: start, End: start + 600000, Value: 10, Values: map[string]float64{"app:duplicate": 10}})
	}
	report := func(count int) fields { return dailyReport(date, count, records, nil, nil, focusState{}, nil, items) }
	data := report(15)
	result := data["appTime"].(dailyUsageReview)
	if len(result.Apps) != 2 || result.Window != 7 || result.Review == nil || result.Review.From != "2026-12-09" || result.Review.To != "2026-12-15" || result.Review.Over != 6 || result.Review.Days != 6 {
		t.Fatalf("wrong review %+v", result)
	}
	row := result.Apps[0]
	if row.BudgetID != "current" || row.CategoryID != "cat" || row.Limit != 30 || row.Category != "Reading" || row.Package != pkg || row.Minutes != 495 || row.Launches != 26 || row.Days != 13 || row.Complete != 12 || row.Over != 6 || row.EarlierDays != 6 || row.RecentDays != 6 || row.Earlier != 20 || row.Recent != 50 || row.Today == nil || *row.Today != 75 {
		t.Fatalf("wrong comparison %+v", row)
	}
	if data["days"].([]dailyDay)[14].Values["Phone · Reading"] != 75 {
		t.Fatal("different classification used for chart")
	}
	if result.Apps[1].Days != 0 || result.Apps[1].Today != nil {
		t.Fatal("invented data for a missing app")
	}
	single := report(1)["appTime"].(dailyUsageReview)
	if single.Review != nil || single.Window != 0 || single.Apps[0].Over != 0 || single.Apps[0].Minutes != 75 {
		t.Fatal("partial day counted as a completed day")
	}
	for _, prefs := range []dailyRecord{
		{Kind: "preferences", Steps: []string{"appBudget"}},
		{Kind: "preferences", Options: map[string]string{"mode": "Custom", "auto/appReview": "no"}},
		{Kind: "preferences", Options: map[string]string{"mode": "Passive"}},
		{Kind: "preferences", Options: map[string]string{"dismiss/appBudget": "2026-12-16"}},
	} {
		records[0] = prefs
		r := report(15)["appTime"].(dailyUsageReview)
		if r.Review != nil || len(r.Apps) != 2 {
			t.Fatal("review control should keep the report available")
		}
	}
}

func TestDailyUsageLimitValidation(t *testing.T) {
	v := dailyRecord{Kind: "budget", Title: "example.test", Zone: "UTC"}
	for _, n := range []float64{0, 15.5, -30, 1441} {
		v.Value = n
		if v.validate() == nil {
			t.Errorf("accepted invalid allowance %v", n)
		}
	}
	v.Value = 30
	if v.validate() != nil || v.Unit != "min" {
		t.Fatal("allowance should use minutes")
	}
}
