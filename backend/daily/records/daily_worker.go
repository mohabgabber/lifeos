package records

import (
	"slices"
	"time"
)

// Only the opaque item identifier and its next wake time are indexed. The
// shared wall never receives titles, notes, app names or measurements.
func DailyNext(v DailyRecord, now time.Time) time.Time {
	var none time.Time
	zone, e := time.LoadLocation(v.Zone)
	if e != nil || v.Done {
		return none
	}
	now = now.In(zone)
	if v.Kind == "preferences" {
		if v.Options["dailySummary"] != "yes" && v.Options["weeklySummary"] != "yes" && !slices.Contains([]string{"30", "90", "180", "365"}, v.Options["retention"]) {
			return none
		}
		at := time.Date(now.Year(), now.Month(), now.Day(), 20, 0, 0, 0, zone)
		if !at.After(now) {
			at = at.AddDate(0, 0, 1)
		}
		return at
	}
	if v.Kind == "routine-run" {
		if v.Run != nil && !v.Run.Paused && v.Run.Due > 0 && v.Run.Index >= 0 && v.Run.Index < len(v.Flow) && (v.Flow[v.Run.Index].Action == "timer" || v.Run.FocusKey != "") {
			return time.UnixMilli(v.Run.Due)
		}
		return none
	}
	if v.Kind == "shift" {
		return shiftNext(v, now, zone)
	}
	if v.AutoRoutine() || v.ScheduledFocus() {
		start := dailyOccurrence(v, now, zone, 0)
		if v.Reminder > 0 {
			reminder := dailyOccurrence(v, now, zone, time.Duration(v.Reminder)*time.Minute)
			if !reminder.IsZero() && (start.IsZero() || reminder.Before(start)) {
				return reminder
			}
		}
		return start
	}
	if v.Reminder <= 0 || !slices.Contains([]string{"event", "task", "appointment", "shift", "block", "medication", "plan", "routine", "profile", "rule"}, v.Kind) {
		return none
	}
	return dailyOccurrence(v, now, zone, time.Duration(v.Reminder)*time.Minute)
}

func dailyOccurrence(v DailyRecord, now time.Time, zone *time.Location, lead time.Duration) time.Time {
	var none time.Time
	first := time.UnixMilli(v.Start).In(zone).Add(-lead)
	if first.After(now) {
		return first
	}
	if v.Repeat == "" || v.Repeat == "none" {
		return none
	}
	target := now.Add(lead)
	d := time.Date(target.Year(), target.Month(), target.Day(), 0, 0, 0, 0, zone)
	// A recurring occurrence is selected by its start, even for overnight shifts.
	v.End = v.Start
	for i := 0; i < 1462; i++ {
		start, _, ok := DailyOccurs(v, d.AddDate(0, 0, i))
		if !ok {
			continue
		}
		next := time.UnixMilli(start).Add(-lead)
		if next.After(now) {
			return next
		}
	}
	return none
}
