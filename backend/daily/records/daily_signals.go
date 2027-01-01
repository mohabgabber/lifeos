package records

import (
	"encoding/json"
	"lifeos/backend/internal/platform"
	"time"
)

// Invitations from other features are opt-in, with no device readings, event
// names or notes copied into Daily's routine or shared notification payloads.
func (v DailyRecord) OnSignal(event string) bool {
	return v.Kind == "routine" && !v.Done && v.Options["trigger"] == event && v.Options["autoStart"] == "yes" && len(v.Steps) > 0
}

func (v DailyRecord) RecentWake(now time.Time) bool {
	if v.Kind != "sleep" || v.Options["corrected"] == "yes" || v.End-v.Start < 3*3600000 || v.End-v.Start > 16*3600000 {
		return false
	}
	age := now.Sub(time.UnixMilli(v.End))
	return age >= 0 && age < time.Hour && (v.Source == "Health Connect" && v.Confidence != "manual entry" || v.Source == "Sleep API" && v.Confidence == "high estimate")
}

func EachDaily(a platform.AppRequest, kind string, visit func(platform.AppItem, DailyRecord) error) error {
	cursor := ""
	for {
		page, next, e := a.Items([]string{kind}, cursor)
		if e != nil {
			return e
		}
		for _, row := range page {
			if !row.Owned {
				continue
			}
			var v DailyRecord
			if e = json.Unmarshal(row.Data, &v); e != nil {
				return e
			}
			if e = visit(row, v); e != nil {
				return e
			}
		}
		if next == "" {
			return nil
		}
		cursor = next
	}
}

func ShiftDue(v DailyRecord, at time.Time, lead time.Duration) bool {
	loc, e := time.LoadLocation(v.Zone)
	return e == nil && dailyOccurrence(v, at.Add(-time.Millisecond).In(loc), loc, lead).Equal(at)
}

func shiftNext(v DailyRecord, now time.Time, zone *time.Location) time.Time {
	next := dailyOccurrence(v, now, zone, 0)
	earlier := func(lead time.Duration) {
		t := dailyOccurrence(v, now, zone, lead)
		if !t.IsZero() && (next.IsZero() || t.Before(next)) {
			next = t
		}
	}
	earlier(time.Duration(v.Start-v.End) * time.Millisecond)
	if v.Reminder > 0 {
		earlier(time.Duration(v.Reminder) * time.Minute)
	}
	return next
}
