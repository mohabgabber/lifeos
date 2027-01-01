package daily

import (
	dailymodel "lifeos/backend/daily/model"
	dailyrecords "lifeos/backend/daily/records"
	"testing"
	"time"
)

func TestDailyRecommendationSwitches(t *testing.T) {
	prefs := dailyrecords.DailyRecord{Kind: "preferences", Title: "Daily", Zone: "UTC", Options: map[string]string{"mode": "Custom", "auto/goalReview": "no"}}
	days := make([]dailymodel.DailyDay, 16)
	for i := range days {
		days[i] = dailymodel.DailyDay{Day: time.Date(2026, 1, 1+i, 0, 0, 0, 0, time.UTC).Format(time.DateOnly), Values: map[string]float64{"sleep": float64(4 + i%2), "focus": float64(i%2 + 1)}}
	}
	check := func(expected string) {
		t.Helper()
		result := dailyrecords.DailyAdvice(days, map[string]float64{"sleep": 7}, prefs)
		if len(result) != 1 || result[0]["code"] != expected {
			t.Fatal(expected, result)
		}
	}
	check("sleep/focus")
	prefs.Options["auto/goalReview"] = "yes"
	prefs.Options["auto/linksReview"] = "no"
	check("sleep")
	prefs.Options["mode"] = "Passive"
	if prefs.Permits("goalReview") || prefs.Permits("routineTime") {
		t.Fatal("passive mode")
	}
	prefs.Options["mode"] = "Proactive"
	if !prefs.Permits("linksReview") {
		t.Fatal("custom choice outside custom mode")
	}
	for _, key := range []string{"auto/unknown", "auto/quiet"} {
		prefs.Options[key] = "maybe"
		if prefs.Validate() == nil {
			t.Fatal("invalid option", key)
		}
		delete(prefs.Options, key)
	}
}

func TestDailyPersonalPatternsNeedPairedMeasurements(t *testing.T) {
	days := make([]dailymodel.DailyDay, 19)
	for i := range days {
		days[i] = dailymodel.DailyDay{Day: time.Date(2026, 2, 1+i, 0, 0, 0, 0, time.UTC).Format(time.DateOnly), Values: map[string]float64{"screen": float64(i * 20)}}
		if i > 0 {
			days[i].Values["energy"] = float64(5 - (i-1)/4)
		}
	}
	prefs := dailyrecords.DailyRecord{Options: map[string]string{}}
	out := dailyrecords.DailyAdvice(days, nil, prefs)
	if len(out) != 1 || out[0]["code"] != "screen/energyNext" || out[0]["count"] != 17 || out[0]["to"] != days[17].Day || out[0]["mean"].(float64) > -.9 || out[0]["experiment"] == "" {
		t.Fatal(out)
	}
	prefs.Options["dismiss/screen/energyNext"] = days[18].Day
	if len(dailyrecords.DailyAdvice(days, nil, prefs)) != 0 {
		t.Fatal("dismissed advice resurfaced")
	}
	delete(prefs.Options, "dismiss/screen/energyNext")
	for i := 1; i <= 5; i++ {
		delete(days[i].Values, "energy")
	}
	if len(dailyrecords.DailyAdvice(days, nil, prefs)) != 0 {
		t.Fatal("counted missing samples or today")
	}
}
