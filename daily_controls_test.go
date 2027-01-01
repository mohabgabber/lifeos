package main

import (
	"testing"
	"time"
)

func TestDailyIndependentStarts(t *testing.T) {
	t.Setenv("LIFEOS_SECURITY_KEY", randomID())
	db := financeTestDatabase(t)
	now := time.Now().UTC().Truncate(time.Minute)
	for _, block := range []string{"routineWork", "focusWork"} {
		t.Run(block, func(t *testing.T) {
			tx, e := db.BeginTx(t.Context(), nil)
			if e != nil {
				t.Fatal(e)
			}
			defer tx.Rollback()
			a := appRequest{t.Context(), tx, appSession{App: "daily", Session: digest("two"), member: member{ID: "two"}}}
			prefs := dailyRecord{Kind: "preferences", Title: "Daily", Zone: "UTC", Options: map[string]string{"mode": "Custom", "auto/" + block: "no"}}
			start := now.AddDate(0, 0, -1)
			plan := dailyRecord{Kind: "routine", Title: "Routine", Repeat: "daily", Zone: "UTC", Start: start.UnixMilli(), End: start.UnixMilli(), Steps: []string{"Stretch"}, Options: map[string]string{"autoStart": "yes", "trigger": "Work"}}
			timer := dailyRecord{Kind: "profile", Title: "Focus", Repeat: "daily", Zone: "UTC", Start: start.UnixMilli(), End: start.Add(25 * time.Minute).UnixMilli(), Options: map[string]string{"autoFocus": "yes", "focusWhen": "Work"}}
			for _, v := range []dailyRecord{prefs, plan, timer} {
				if e = dailyApply(a, dailyAccess{"daily": a, "mind": a}, dailyChange{Entry: v, Token: randomID()}); e != nil {
					t.Fatal(e)
				}
			}
			if e = a.dailySignal("Work", now); e != nil {
				t.Fatal(e)
			}
			var routines, timers int
			if e = tx.QueryRow("SELECT count(*) FILTER(WHERE app='daily' AND kind='routine-run'),count(*) FILTER(WHERE app='mind' AND kind='timer') FROM lifeos_item WHERE owner='two'").Scan(&routines, &timers); e != nil {
				t.Fatal(e)
			}
			if routines+timers != 1 || (routines == 0) != (block == "routineWork") {
				t.Fatal("unexpected starts", routines, timers)
			}
			for _, trigger := range []string{"After work", "Scheduled", "Routine", "Completion"} {
				if ok, e := a.canScheduleFocus(trigger); !ok || e != nil {
					t.Fatal("unrelated focus blocked", trigger, e)
				}
			}
			for _, trigger := range []string{"After work", "Wake", "Scheduled"} {
				if ok, e := a.automaticRoutinesAllowed(trigger); !ok || e != nil {
					t.Fatal("unrelated routine blocked", trigger, e)
				}
			}
		})
	}
}

func TestDailyRecommendationSwitches(t *testing.T) {
	prefs := dailyRecord{Kind: "preferences", Title: "Daily", Zone: "UTC", Options: map[string]string{"mode": "Custom", "auto/goalReview": "no"}}
	days := make([]dailyDay, 16)
	for i := range days {
		days[i] = dailyDay{Day: time.Date(2026, 1, 1+i, 0, 0, 0, 0, time.UTC).Format(time.DateOnly), Values: map[string]float64{"sleep": float64(4 + i%2), "focus": float64(i%2 + 1)}}
	}
	check := func(expected string) {
		t.Helper()
		result := dailyAdvice(days, map[string]float64{"sleep": 7}, prefs)
		if len(result) != 1 || result[0]["code"] != expected {
			t.Fatal(expected, result)
		}
	}
	check("sleep/focus")
	prefs.Options["auto/goalReview"] = "yes"
	prefs.Options["auto/linksReview"] = "no"
	check("sleep")
	prefs.Options["mode"] = "Passive"
	if prefs.permits("goalReview") || prefs.permits("routineTime") {
		t.Fatal("passive mode")
	}
	prefs.Options["mode"] = "Proactive"
	if !prefs.permits("linksReview") {
		t.Fatal("custom choice outside custom mode")
	}
	for _, key := range []string{"auto/unknown", "auto/quiet"} {
		prefs.Options[key] = "maybe"
		if prefs.validate() == nil {
			t.Fatal("invalid option", key)
		}
		delete(prefs.Options, key)
	}
}

func TestDailyPersonalPatternsNeedPairedMeasurements(t *testing.T) {
	days := make([]dailyDay, 19)
	for i := range days {
		days[i] = dailyDay{Day: time.Date(2026, 2, 1+i, 0, 0, 0, 0, time.UTC).Format(time.DateOnly), Values: map[string]float64{"screen": float64(i * 20)}}
		if i > 0 {
			days[i].Values["energy"] = float64(5 - (i-1)/4)
		}
	}
	prefs := dailyRecord{Options: map[string]string{}}
	out := dailyAdvice(days, nil, prefs)
	if len(out) != 1 || out[0]["code"] != "screen/energyNext" || out[0]["count"] != 17 || out[0]["to"] != days[17].Day || out[0]["mean"].(float64) > -.9 || out[0]["experiment"] == "" {
		t.Fatal(out)
	}
	prefs.Options["dismiss/screen/energyNext"] = days[18].Day
	if len(dailyAdvice(days, nil, prefs)) != 0 {
		t.Fatal("dismissed advice resurfaced")
	}
	delete(prefs.Options, "dismiss/screen/energyNext")
	for i := 1; i <= 5; i++ {
		delete(days[i].Values, "energy")
	}
	if len(dailyAdvice(days, nil, prefs)) != 0 {
		t.Fatal("counted missing samples or today")
	}
}
