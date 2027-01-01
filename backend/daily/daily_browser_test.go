package daily

import (
	"context"
	dailymodel "lifeos/backend/daily/model"
	dailyrecords "lifeos/backend/daily/records"
	"strings"
	"testing"
	"time"
)

func TestDailyBrowserIsDetailOnly(t *testing.T) {
	day := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	x := dailyrecords.DailyRecord{Kind: "usage", Title: "App time", Source: "Windows", Start: day.UnixMilli(), End: day.Add(time.Hour).UnixMilli(), Value: 45, Zone: "UTC", Values: map[string]float64{"app:PC · Chrome": 45}}
	y := dailyrecords.DailyRecord{Kind: "browser", Title: "Browsing time", Source: "Chrome", Start: x.Start, End: x.End, Zone: "UTC", Values: map[string]float64{"site:example.org": 30}}
	if err := y.Validate(); err != nil {
		t.Fatal(err)
	}
	data := dailyrecords.DailyReport(day, 1, []dailyrecords.DailyRecord{x, y}, nil, nil, dailymodel.FocusState{}, nil, nil)
	if data["days"].([]dailymodel.DailyDay)[0].Values["screen"] != 45 || data["digital"].(map[string]map[string]float64)["2026-01-01"]["site:example.org"] != 30 {
		t.Fatal("double counted the web detail or dropped the breakdown")
	}
	y.Values = map[string]float64{"site:example.org/secret": 1}
	if y.Validate() == nil {
		t.Fatal("path accepted")
	}
	y.Values = map[string]float64{"site:example.org": 61}
	if y.Validate() == nil {
		t.Fatal("elapsed time exceeded")
	}
	x2 := x
	x2.Source = "Android"
	if total := dailyrecords.CombineDeviceUsage([]dailyrecords.DailyRecord{x, x2}, time.UTC)[0].Value; total != 60 {
		t.Fatalf("legacy samples exceeded observed time: %v", total)
	}
}

func TestDailyCalendarPrivacyAndCivilDays(t *testing.T) {
	for _, raw := range []string{"https://127.0.0.1/secret", "webcal://192.168.1.1/secret", "http://example.org/secret", "https://name:secret@example.org/file", "https://example.org:123/secret", "https://device.local/secret"} {
		if _, err := dailyrecords.PrivateCalendarURL(raw); err == nil || strings.Contains(err.Error(), "secret") {
			t.Fatal("unsafe subscription URL")
		}
	}
	if got, err := dailyrecords.PrivateCalendarURL("WEBCAL://calendar.example.org/private?k=abc"); err != nil || got != "https://calendar.example.org/private?k=abc" {
		t.Fatal("webcal normalization")
	}
	for _, tc := range []struct {
		date  string
		hours int
	}{{"20260308", 23}, {"20261101", 25}} {
		start, _ := time.Parse("20060102", tc.date)
		feed := strings.Join([]string{"BEGIN:VCALENDAR", "VERSION:2.0", "PRODID:-//LifeOS//EN", "BEGIN:VEVENT", "UID:allday", "DTSTAMP:20260101T000000Z", "DTSTART;VALUE=DATE:" + tc.date, "RRULE:FREQ=DAILY;COUNT=2", "SUMMARY:Day", "END:VEVENT", "END:VCALENDAR", ""}, "\r\n")
		events, err := dailymodel.ParseSubscription(context.Background(), []byte(feed), "America/New_York", start)
		if err != nil || len(events) != 2 || events[0].End != events[1].Start || events[0].End-events[0].Start != int64(tc.hours)*3600000 || events[1].End-events[1].Start != 86400000 {
			t.Fatal(tc, events, err)
		}
	}
}
