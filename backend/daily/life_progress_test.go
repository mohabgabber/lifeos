package daily

import (
	dailymodel "lifeos/backend/daily/model"
	dailyrecords "lifeos/backend/daily/records"
	healthmodel "lifeos/backend/health/model"
	"testing"
)

func TestLifeScoringReconcilesCorrections(t *testing.T) {
	today := "2026-12-27"
	log := dailymodel.LifeLog{Days: map[string]dailymodel.LifeScore{}, Goal: 4}
	goals := map[string]float64{"steps": 5000, "water": 2000, "protein": 60}
	data := []healthmodel.HealthDay{{Day: today, Values: map[string]float64{"steps": 6000, "water": 3000, "meals": 3}}}
	for i := 0; i < 3; i++ {
		dailyrecords.LifeScores("health", data, goals, &log, today)
		if n := log.Days[today].Xp(); n != 100 {
			t.Fatalf("unexpected XP on sync %d: %d", i, n)
		}
	}
	data[0].Values["steps"] = 3500
	data[0].Values["protein"] = 70
	dailyrecords.LifeScores("health", data, goals, &log, today)
	if n := log.Days[today].Xp(); n != 90 {
		t.Fatalf("corrected XP %d", n)
	}
	data[0].Values = map[string]float64{}
	dailyrecords.LifeScores("health", data, goals, &log, today)
	if len(log.Days) != 0 {
		t.Fatal("deleted data left awards behind")
	}
	log.Mode = "Vacation"
	log.Days[today] = dailymodel.LifeScore{Pause: true}
	dailyrecords.LifeScores("health", data, goals, &log, dailymodel.LifeShift(today, 1))
	if log.Days[today].Xp() != 0 {
		t.Fatal("vacation mistaken for planned recovery")
	}
}

func TestLifeChallengesRequireObservedDays(t *testing.T) {
	q := dailymodel.LifeQuest{Start: "2026-12-20", Metric: "screen", Outcome: "mood", Threshold: 120, Days: 7, Target: 3}
	days := []healthmodel.HealthDay{
		{Day: "2026-12-19", Values: map[string]float64{"screen": 50}},
		{Day: "2026-12-20", Values: map[string]float64{"screen": 50, "mood": 4}},
		{Day: "2026-12-21", Values: map[string]float64{"mood": 5}},
		{Day: "2026-12-22", Values: map[string]float64{"screen": 150, "mood": 2}},
		{Day: "2026-12-23", Values: map[string]float64{"screen": 100}},
		{Day: "2026-12-24", Values: map[string]float64{"screen": 60, "mood": 3}},
	}
	n, tracked, a, b := dailyrecords.LifeQuestInfo(q, days, "2026-12-24")
	if n != 2 || tracked != 3 || len(a) != 1 || a[0] != 4 || len(b) != 1 || b[0] != 2 {
		t.Fatal(n, tracked, a, b)
	}
}

func TestLifeTeamsAndBreaks(t *testing.T) {
	log := dailymodel.LifeLog{Team: "walk", Joined: "2026-12-14", Goal: 1, Days: map[string]dailymodel.LifeScore{
		"2026-12-07": {Bonus: 100, KM: 99},
		"2026-12-14": {Pause: true, KM: 1.25},
		"2026-12-21": {Bonus: 100, KM: 1.5},
	}}
	if s := dailymodel.LifeShare(log, "2026-12-25"); s.Amount != 2.75 {
		t.Fatal(s)
	}
	if _, _, _, weeks, _, _ := dailymodel.LifeSummary(log, "2026-12-25"); weeks != 2 {
		t.Fatal("unprotected streak", weeks)
	}
	log.Team = ""
	if s := dailymodel.LifeShare(log, "2026-12-25"); s.Amount != 0 {
		t.Fatal("opt-out left a contribution")
	}
	if n := dailymodel.LifeDistance([]dailymodel.RoutePoint{{At: 1, Lon: 179.99}, {At: 60001, Lon: -179.99}, {At: 60001 + 3600000, Lon: -179.98}}); n < 2.2 || n > 2.3 {
		t.Fatal(n)
	}
}
