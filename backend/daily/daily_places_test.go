package daily

import (
	dailymodel "lifeos/backend/daily/model"
	dailyrecords "lifeos/backend/daily/records"
	"lifeos/backend/internal/platform"
	"testing"
	"time"
)

func TestDailyPlacePrivacyAndOverlap(t *testing.T) {
	day := time.Date(2026, 4, 6, 0, 0, 0, 0, time.UTC)
	start := day.Add(10 * time.Hour).UnixMilli()
	visit := dailyrecords.DailyRecord{Kind: "place", Source: "Daily places", Zone: "UTC", Title: "Library", Start: start, End: start + 60*60000}
	if e := visit.Validate(); e != nil {
		t.Fatal(e)
	}
	invalid := visit
	invalid.Shared = true
	if invalid.Validate() == nil {
		t.Fatal("shared visit accepted")
	}
	invalid = visit
	invalid.Values = map[string]float64{"lat": 30}
	if invalid.Validate() == nil {
		t.Fatal("extra measurements accepted")
	}
	work := dailyrecords.DailyRecord{Kind: "work", Start: start + 30*60000, End: start + 70*60000}
	report := dailyrecords.DailyReport(day, 1, []dailyrecords.DailyRecord{visit, work}, nil, nil, dailymodel.FocusState{}, nil, nil)
	totals := report["days"].([]dailymodel.DailyDay)[0].Values
	if totals["named places"] != 60 || totals["tracked"] != 40 {
		t.Fatalf("unexpected totals %v", totals)
	}
	visits := report["places"].(map[string][]platform.Fields)["2026-04-06"]
	if len(visits) != 1 || visits[0]["work"] != float64(30) {
		t.Fatalf("unexpected overlaps %v", visits)
	}
}
