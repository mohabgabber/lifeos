package daily

import (
	dailymodel "lifeos/backend/daily/model"
	dailyrecords "lifeos/backend/daily/records"
	profileservice "lifeos/backend/profile/service"
	"testing"
	"time"
)

func TestDailyRanges(t *testing.T) {
	d := time.Date(2026, 11, 11, 0, 0, 0, 0, time.UTC)
	at := func(h int) int64 { return d.Add(time.Duration(h) * time.Hour).UnixMilli() }
	records := []dailyrecords.DailyRecord{
		{Kind: "sleep", Start: at(-1), End: at(7), Source: "Sleep API"},
		{Kind: "sleep", Start: at(0), End: at(6), Source: "Health Connect"},
		{Kind: "sleep", Start: at(14), End: at(15), Source: "manual"},
		{Kind: "work", Start: at(8), End: at(11)},
		{Kind: "work", Start: at(10), End: at(12)},
		{Kind: "shift", Start: at(8), End: at(13)},
		{Kind: "timeline", Start: at(11), End: at(13), Category: "Reading"},
		{Kind: "usage", Start: at(0), End: at(14), Value: 145, Source: "Android", Values: map[string]float64{"meetingScreen": 17, "workScreen": 70, "during:meetingA": 17}},
		{Kind: "usage", Start: at(0), End: at(13), Value: 100, Source: "Android"},
	}
	x := dailyrecords.DailyReport(d, 1, records, nil, nil, dailymodel.FocusState{}, nil, nil)["days"].([]dailymodel.DailyDay)[0]
	if x.Values["work"] != 240 || x.Values["sleep"] != 7 || x.Values["screen"] != 145 || x.Values["planned"] != 300 || x.Values["tracked"] != 720 {
		t.Fatal(x)
	}
	if x.Values["meetingScreen"] != 17 || x.Values["workScreen"] != 70 || x.Values["during:meetingA"] != 0 {
		t.Fatal("usage disaggregation", x)
	}
	if _, ok := x.Values["mood"]; ok {
		t.Fatal("missing measurement invented")
	}
	zone, _ := time.LoadLocation("America/New_York")
	before := time.Date(2026, 3, 7, 9, 0, 0, 0, zone)
	repeat := dailyrecords.DailyRecord{Kind: "event", Start: before.UnixMilli(), End: before.Add(time.Hour).UnixMilli(), Zone: zone.String(), Repeat: "daily", Reminder: 10}
	next := dailyrecords.DailyNext(repeat, before)
	if !next.Equal(time.Date(2026, 3, 8, 8, 50, 0, 0, zone)) {
		t.Fatal(next)
	}
	repeat.Done = true
	if !dailyrecords.DailyNext(repeat, before).IsZero() {
		t.Fatal("completed reminder")
	}
	if (profileservice.Preferences{DefaultApp: "mind"}).DailyView(true).DefaultApp != "daily" || (profileservice.Preferences{DefaultApp: "daily"}).DailyView(false).DefaultApp != "health" {
		t.Fatal("client alias")
	}
}
