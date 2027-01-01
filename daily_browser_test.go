package main

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestDailyPairedBrowserChanges(t *testing.T) {
	t.Setenv("LIFEOS_SECURITY_KEY", randomID())
	db := financeTestDatabase(t)
	call := settingsClient(t, &server{db: db, zone: time.UTC, passwordSlots: make(chan struct{}, 2)})
	day := time.Now().UTC().Truncate(24*time.Hour).AddDate(0, 0, -1)
	board := fields{"day": day.Format(time.DateOnly), "zone": "UTC", "days": 1}
	send := func(member string, n int, code int) {
		raw := dailyRecord{Kind: "browser", Title: "Browsing time", Source: "Chrome", Start: day.UnixMilli(), End: day.Add(time.Duration(n) * time.Minute).UnixMilli(), Zone: "UTC", Values: map[string]float64{"site:example.org": float64(n)}}
		changes := []dailyChange{{Token: randomID(), Entry: raw, External: "chrome/test-install/one-day"}}
		call(member, "v1/daily/sync", fields{"day": board["day"], "zone": "UTC", "days": 1, "browserMember": "one", "changes": changes}, code)
	}
	send("two", 12, 403)
	send("one", 12, 200)
	send("one", 8, 200)
	send("one", 12, 200)
	other := call("two", "v1/daily/board", board, 200)
	if len(other["items"].([]any)) != 0 {
		t.Fatal("another account received private time")
	}
	out := call("one", "v1/daily/board", board, 200)
	items := out["items"].([]any)
	if len(items) != 1 {
		t.Fatal("duplicate day snapshots", len(items))
	}
	values := items[0].(map[string]any)["data"].(map[string]any)["values"].(map[string]any)
	if values["site:example.org"] != 12.0 {
		t.Fatal("older sync replaced current totals")
	}
}
func TestDailyBrowserIsDetailOnly(t *testing.T) {
	day := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	x := dailyRecord{Kind: "usage", Title: "App time", Source: "Windows", Start: day.UnixMilli(), End: day.Add(time.Hour).UnixMilli(), Value: 45, Zone: "UTC", Values: map[string]float64{"app:PC · Chrome": 45}}
	y := dailyRecord{Kind: "browser", Title: "Browsing time", Source: "Chrome", Start: x.Start, End: x.End, Zone: "UTC", Values: map[string]float64{"site:example.org": 30}}
	if err := y.validate(); err != nil {
		t.Fatal(err)
	}
	data := dailyReport(day, 1, []dailyRecord{x, y}, nil, nil, focusState{}, nil, nil)
	if data["days"].([]dailyDay)[0].Values["screen"] != 45 || data["digital"].(map[string]map[string]float64)["2026-01-01"]["site:example.org"] != 30 {
		t.Fatal("double counted the web detail or dropped the breakdown")
	}
	y.Values = map[string]float64{"site:example.org/secret": 1}
	if y.validate() == nil {
		t.Fatal("path accepted")
	}
	y.Values = map[string]float64{"site:example.org": 61}
	if y.validate() == nil {
		t.Fatal("elapsed time exceeded")
	}
	x2 := x
	x2.Source = "Android"
	if total := combineDeviceUsage([]dailyRecord{x, x2}, time.UTC)[0].Value; total != 60 {
		t.Fatalf("legacy samples exceeded observed time: %v", total)
	}
}
func TestDailyCalendarPrivacyAndCivilDays(t *testing.T) {
	for _, raw := range []string{"https://127.0.0.1/secret", "webcal://192.168.1.1/secret", "http://example.org/secret", "https://name:secret@example.org/file", "https://example.org:123/secret", "https://device.local/secret"} {
		if _, err := privateCalendarURL(raw); err == nil || strings.Contains(err.Error(), "secret") {
			t.Fatal("unsafe subscription URL")
		}
	}
	if got, err := privateCalendarURL("WEBCAL://calendar.example.org/private?k=abc"); err != nil || got != "https://calendar.example.org/private?k=abc" {
		t.Fatal("webcal normalization")
	}
	for _, tc := range []struct {
		date  string
		hours int
	}{{"20260308", 23}, {"20261101", 25}} {
		start, _ := time.Parse("20060102", tc.date)
		feed := strings.Join([]string{"BEGIN:VCALENDAR", "VERSION:2.0", "PRODID:-//LifeOS//EN", "BEGIN:VEVENT", "UID:allday", "DTSTAMP:20260101T000000Z", "DTSTART;VALUE=DATE:" + tc.date, "RRULE:FREQ=DAILY;COUNT=2", "SUMMARY:Day", "END:VEVENT", "END:VCALENDAR", ""}, "\r\n")
		events, err := parseSubscription(context.Background(), []byte(feed), "America/New_York", start)
		if err != nil || len(events) != 2 || events[0].End != events[1].Start || events[0].End-events[0].Start != int64(tc.hours)*3600000 || events[1].End-events[1].Start != 86400000 {
			t.Fatal(tc, events, err)
		}
	}
}
