package sessions

import (
	"lifeos/backend/activity"
	dailyrecords "lifeos/backend/daily/records"
	"lifeos/backend/internal/platform"
	"time"
)

// An observation is acted on when received. A late sleep import can never
// retrospectively finish a morning routine. A shift uses planned local time.
func DailySignal(a platform.AppRequest, event string, now time.Time) error {
	// Focus and routine approvals are independent for the same shift.
	if e := focusSignal(a, event, now); e != nil {
		return e
	}
	ok, e := dailyrecords.AutomaticRoutinesAllowed(a, event)
	if e != nil || !ok {
		return e
	}
	return dailyrecords.EachDaily(a, "routine", func(row platform.AppItem, v dailyrecords.DailyRecord) error {
		if !v.OnSignal(event) {
			return nil
		}
		loc, err := time.LoadLocation(v.Zone)
		if err != nil {
			return err
		}
		d := now.In(loc)
		day := time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, loc)
		occurrence := v
		occurrence.End = occurrence.Start
		if _, _, ok := dailyrecords.DailyOccurs(occurrence, day); !ok {
			return nil
		}
		return StartRun(a, row, v, now, now, "signal", -1)
	})
}

func shiftBoundary(a platform.AppRequest, v dailyrecords.DailyRecord, due, now time.Time) error {
	if now.Sub(due) >= time.Hour || v.Done {
		return nil
	}
	if dailyrecords.ShiftDue(v, due, time.Duration(v.Start-v.End)*time.Millisecond) {
		if e := DailySignal(a, "After work", now); e != nil {
			return e
		}
	}
	if dailyrecords.ShiftDue(v, due, 0) && now.UnixMilli() < due.UnixMilli()+v.End-v.Start {
		if e := DailySignal(a, "Work", now); e != nil {
			return e
		}
	}
	if v.Reminder > 0 && dailyrecords.ShiftDue(v, due, time.Duration(v.Reminder)*time.Minute) {
		return activity.Notice(a, "daily-reminder", due.UTC().Truncate(5*time.Minute).Format(time.RFC3339))
	}
	return nil
}

func scheduleSignals(a platform.AppRequest, v dailyrecords.DailyRecord, imported bool, now time.Time) error {
	if imported && v.RecentWake(now) {
		return DailySignal(a, "Wake", now)
	}
	if v.OnSignal("Work") || v.OnSignal("After work") || v.ApprovedFocus() && !v.ScheduledFocus() {
		// Shifts written by older clients might only have a reminder or no index.
		return dailyrecords.EachDaily(a, "shift", func(x platform.AppItem, shift dailyrecords.DailyRecord) error {
			return dailySchedule(a, x.ID, shift, now)
		})
	}
	return nil
}
