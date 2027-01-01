package daily

import (
	dailymodel "lifeos/backend/daily/model"
	"testing"
	"time"
)

func TestDailyOnlyNormalizeAndReset(t *testing.T) {
	groups := []dailymodel.LimitGroup{{Daily: 45, Weekend: 60, Weekly: 10, ResetMinute: 90, Zone: "UTC", Targets: []string{"phone"}}, {Weekly: 90}}
	if !dailymodel.DailyOnly(groups) || dailymodel.DailyOnly(groups) || groups[0].Daily != 45 || groups[0].Targets[0] != "phone" || groups[1].Daily != 0 || !groups[1].NeedsDaily || groups[1].Rule(time.Now()) != "Allowed" {
		t.Fatal(groups)
	}
	groups[1].Daily = 25
	if !dailymodel.DailyOnly(groups) || groups[1].NeedsDaily {
		t.Fatal(groups)
	}
	for _, tt := range []struct {
		zone, day string
		hours     int
	}{{"Africa/Cairo", "2026-04-24", 23}, {"America/New_York", "2026-11-01", 25}, {"UTC", "2026-01-01", 24}} {
		loc, e := time.LoadLocation(tt.zone)
		if e != nil {
			t.Fatal(e)
		}
		at, e := time.ParseInLocation("2006-01-02 15", tt.day+" 12", loc)
		if e != nil {
			t.Fatal(e)
		}
		g := groups[0]
		g.Zone = tt.zone
		start, reset := g.Window(at)
		if start.Format(time.DateOnly) != tt.day || reset.Hour() != 0 || reset.Sub(start) != time.Duration(tt.hours)*time.Hour {
			t.Fatalf("%v to %v", start, reset)
		}
	}
}

func TestDailyOnlyConcurrentUsage(t *testing.T) {
	g := dailymodel.LimitGroup{ID: "group", Daily: 45, Weekend: 60, Weekly: 6, ResetMinute: 100, Zone: "UTC"}
	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	day, _ := g.Window(now)
	t0 := day.UnixMilli()
	const minute = 60000
	intervals := []dailymodel.LimitInterval{
		{Group: g.ID, Start: t0 - minute, End: t0 + minute, Device: "android"},
		{Group: g.ID, Start: t0, End: t0 + 15*minute, Device: "windows"},
		{Group: g.ID, Start: t0, End: t0 + 15*minute, Device: "windows"},
		{Group: g.ID, Start: t0 + minute, End: t0 + 10*minute, Device: "browser"},
		{Group: g.ID, Start: t0 + 16*minute, End: t0 + 32*minute, Device: "android"},
		{Group: g.ID, Start: t0 + 32*minute, End: t0 + 40*minute, Event: "attempt"},
	}
	v := g.View(now, intervals, nil, "")
	if v.Used != 31*minute || v.Remaining != 14*minute || v.Blocked != "" {
		t.Fatal(v)
	}
}
