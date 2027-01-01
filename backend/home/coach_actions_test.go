package home

import (
	dailymodel "lifeos/backend/daily/model"
	dailyrecords "lifeos/backend/daily/records"
	healthmodel "lifeos/backend/health/model"
	homemodel "lifeos/backend/home/model"
	homeservice "lifeos/backend/home/service"
	"strings"
	"testing"
	"time"
)

func TestCoachPersonalActions(t *testing.T) {
	history := func(values map[string]float64) []healthmodel.HealthDay {
		days := make([]healthmodel.HealthDay, 8)
		for i := range days[:7] {
			days[i].Values = values
		}
		return days
	}
	for _, tc := range []struct {
		app     string
		values  map[string]float64
		profile map[string]string
		want    string
	}{
		{"health", map[string]float64{"steps": 4300}, map[string]string{"steps": "7000"}, "walk after"},
		{"health", map[string]float64{"sleep": 6.5}, map[string]string{"sleep": "8"}, "30 extra minutes"},
		{"health", map[string]float64{"kcal": 1800}, map[string]string{"kcal": "2250"}, "If you logged all your meals"},
		{"health", map[string]float64{"protein": 55}, map[string]string{"protein": "75"}, "add a serving"},
		{"daily", map[string]float64{"work": 540, "planned": 480, "overtime": 60}, nil, "alarm 15 minutes"},
		{"daily", map[string]float64{"work": 380, "planned": 480, "overtime": 0}, nil, "first 20 minutes"},
		{"daily", map[string]float64{"focus": 32}, map[string]string{"focus": "45"}, "13 minutes"},
		{"daily", map[string]float64{"night": 56}, nil, "10 pm and 6 am"},
		{"daily", map[string]float64{"social": 63}, nil, "social apps closed"},
	} {
		days := history(tc.values)
		_, tips := dailyrecords.CoachStats(tc.app, days, tc.profile)
		if len(tips) == 0 || !strings.Contains(tips[0], tc.want) {
			t.Fatal(tc.want, tips)
		}
		if dailyrecords.LocalBrief(tc.app, days, tips) != tips[0] {
			t.Fatal("offline briefing lost the action")
		}
	}
	today := []healthmodel.HealthDay{{Values: map[string]float64{"kcal": 250, "steps": 80, "work": 20, "planned": 500}}}
	_, tips := dailyrecords.CoachStats("health", today, map[string]string{"mode": "Recovery", "steps": "8000", "kcal": "2200"})
	if strings.Contains(strings.Join(tips, " "), "snack") || strings.Contains(strings.Join(tips, " "), "walk") {
		t.Fatal(tips)
	}
	_, tips = dailyrecords.CoachStats("daily", today, nil)
	if strings.Contains(strings.Join(tips, " "), "less work") {
		t.Fatal(tips)
	}
}

func TestCoachMeaningAndScope(t *testing.T) {
	in := dailyrecords.CoachInput{Op: "event", Period: "2026-12-28/2/close", Days: []healthmodel.HealthDay{{Day: "2026-12-28", Values: map[string]float64{"night": 55, "social": 51, "sleep": 7}}}}
	profile := map[string]string{"response/social": "Dismiss · 2026-12-26", "screen": "120"}
	stats, tips := dailyrecords.CoachStats("daily", in.Days, profile)
	tips, _ = dailymodel.RankedCoachAdvice(tips, profile, stats, time.Now())
	if len(tips) != 0 {
		t.Fatal(tips)
	}
	prompt, ok := homemodel.CoachPrompt(homeservice.CoachSummary("daily", in, profile, stats, tips))
	if !ok || strings.Contains(prompt, "sleep") || strings.Contains(prompt, "/close") || strings.Contains(prompt, "\"night\"") || !strings.Contains(prompt, "10 pm and 6 am") {
		t.Fatal(prompt)
	}
	stats, tips = dailyrecords.CoachStats("health", in.Days, profile)
	prompt, _ = homemodel.CoachPrompt(homeservice.CoachSummary("health", in, profile, stats, tips))
	if strings.Contains(prompt, "phone screen") || strings.Contains(prompt, "social app") {
		t.Fatal(prompt)
	}
	profile["share"] = "yes"
	stats, tips = dailyrecords.CoachStats("health", in.Days, profile)
	prompt, _ = homemodel.CoachPrompt(homeservice.CoachSummary("health", in, profile, stats, tips))
	if !strings.Contains(prompt, "phone screen minutes") {
		t.Fatal(prompt)
	}
	if homemodel.UsefulBrief("Assumption: night refers to a psychological state. Try 20 minutes.") || homemodel.UsefulBrief("Compare active and rest days for 7 days.") || !homemodel.UsefulBrief("You spent 50 minutes scrolling. Leave your phone in the hall at dinner.") {
		t.Fatal("brief quality check")
	}
}

func TestCoachSocialClassification(t *testing.T) {
	apps := dailyrecords.DailyAppTimes{"com.instagram.android": {Category: "Work"}, "other": {Category: "Social media"}}
	values := map[string]float64{}
	apps.Observe(dailyrecords.DailyRecord{Values: map[string]float64{"app:com.instagram.android": 60, "app:other": 10, "app:com.reddit.frontpage": 15, "app:com.whatsapp": 80, "site:reddit.com": 70}}, 0, 1, values)
	if values["social"] != 25 {
		t.Fatal(values)
	}
}
