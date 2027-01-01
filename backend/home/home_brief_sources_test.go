package home

import (
	dailymodel "lifeos/backend/daily/model"
	dailyrecords "lifeos/backend/daily/records"
	"testing"
	"time"
)

func TestHomeBriefSensorOnly(t *testing.T) {
	day := time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC)
	v := dailyrecords.DailyRecord{Kind: "measurement", Category: "steps", Value: 345, Start: day.Add(time.Hour).UnixMilli()}
	state := dailyrecords.DailyReport(day, 1, []dailyrecords.DailyRecord{v}, nil, nil, dailymodel.FocusState{}, nil, nil)
	if got := state["days"].([]dailymodel.DailyDay)[0].Values["steps"]; got != 345 {
		t.Fatal(got)
	}
}
