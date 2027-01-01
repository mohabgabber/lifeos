package daily

import (
	dailyrecords "lifeos/backend/daily/records"
	"testing"
	"time"
)

func TestDailyShiftOvernight(t *testing.T) {
	start := time.Date(2026, 12, 9, 22, 0, 0, 0, time.UTC)
	shift := dailyrecords.DailyRecord{Zone: "UTC", Repeat: "weekly", Start: start.UnixMilli(), End: start.Add(8 * time.Hour).UnixMilli()}
	for _, c := range []struct {
		hours int
		want  bool
	}{{-1, false}, {0, true}, {3, true}, {8, false}} {
		at := start.AddDate(0, 0, 7).Add(time.Duration(c.hours) * time.Hour)
		if _, _, active := dailyrecords.DailyBetween(shift, at, at.Add(time.Millisecond)); active != c.want {
			t.Fatal("shift boundary", at)
		}
	}
}
