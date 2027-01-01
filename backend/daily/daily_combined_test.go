package daily

import (
	dailyrecords "lifeos/backend/daily/records"
	"testing"
	"time"
)

func TestPCAndPhoneActivity(t *testing.T) {
	day := time.Now().UTC().Add(-time.Hour * 24).Truncate(24 * time.Hour)
	pc := dailyrecords.DailyRecord{Kind: "usage", Title: "App time", Source: "Windows", Zone: "UTC", Start: day.UnixMilli(), End: day.Add(30 * time.Minute).UnixMilli(), Value: 1, Values: map[string]float64{"slot:0": 60, "app:PC · Editor": 1}}
	phone := dailyrecords.DailyRecord{Kind: "usage", Title: "App time", Source: "Android", Zone: "UTC", Start: pc.Start, End: pc.End, Value: 1, Values: map[string]float64{"slot:0": 15, "app:Music": 1}}
	if err := pc.Validate(); err != nil {
		t.Fatal(err)
	}
	if (dailyrecords.DeviceSample{External: "pc/test-install/2026-01-01", Entry: pc}).Source(time.Now()) != "usage" {
		t.Fatal("invalid PC sample")
	}
	combined := dailyrecords.CombineDeviceUsage([]dailyrecords.DailyRecord{phone, pc, phone}, time.UTC)
	if len(combined) != 1 || combined[0].Value != 1.5 || combined[0].Values["overlap"] != .5 || combined[0].Values["app:Music"] != 1 || combined[0].Values["app:PC · Editor"] != 1 {
		t.Fatal(combined)
	}
	if pc.Value != 1 || pc.Values["app:Music"] != 0 {
		t.Fatal("changed raw data")
	}
}
