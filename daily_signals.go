package main

import (
	"encoding/json"
	"time"
)

// Invitations from other features are opt-in, with no device readings, event
// names or notes copied into Daily's routine or shared notification payloads.
func (v dailyRecord) onSignal(event string) bool {
	return v.Kind == "routine" && !v.Done && v.Options["trigger"] == event && v.Options["autoStart"] == "yes" && len(v.Steps) > 0
}

func (v dailyRecord) recentWake(now time.Time) bool {
	if v.Kind != "sleep" || v.Options["corrected"] == "yes" || v.End-v.Start < 3*3600000 || v.End-v.Start > 16*3600000 {
		return false
	}
	age := now.Sub(time.UnixMilli(v.End))
	return age >= 0 && age < time.Hour && (v.Source == "Health Connect" && v.Confidence != "manual entry" || v.Source == "Sleep API" && v.Confidence == "high estimate")
}

func (a appRequest) eachDaily(kind string, visit func(appItem, dailyRecord) error) error {
	cursor := ""
	for {
		page, next, e := a.items([]string{kind}, cursor)
		if e != nil {
			return e
		}
		for _, row := range page {
			if !row.Owned {
				continue
			}
			var v dailyRecord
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

// An observation is acted on when received. A late sleep import can never
// retrospectively finish a morning routine. A shift uses planned local time.
func (a appRequest) dailySignal(event string, now time.Time) error {
	// Focus and routine approvals are independent for the same shift.
	if e := a.focusSignal(event, now); e != nil {
		return e
	}
	ok, e := a.automaticRoutinesAllowed(event)
	if e != nil || !ok {
		return e
	}
	return a.eachDaily("routine", func(row appItem, v dailyRecord) error {
		if !v.onSignal(event) {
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
		if _, _, ok := dailyOccurs(occurrence, day); !ok {
			return nil
		}
		return a.startRun(row, v, now, now, "signal", -1)
	})
}

func shiftDue(v dailyRecord, at time.Time, lead time.Duration) bool {
	loc, e := time.LoadLocation(v.Zone)
	return e == nil && dailyOccurrence(v, at.Add(-time.Millisecond).In(loc), loc, lead).Equal(at)
}

func shiftNext(v dailyRecord, now time.Time, zone *time.Location) time.Time {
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

func (a appRequest) shiftBoundary(v dailyRecord, due, now time.Time) error {
	if now.Sub(due) >= time.Hour || v.Done {
		return nil
	}
	if shiftDue(v, due, time.Duration(v.Start-v.End)*time.Millisecond) {
		if e := a.dailySignal("After work", now); e != nil {
			return e
		}
	}
	if shiftDue(v, due, 0) && now.UnixMilli() < due.UnixMilli()+v.End-v.Start {
		if e := a.dailySignal("Work", now); e != nil {
			return e
		}
	}
	if v.Reminder > 0 && shiftDue(v, due, time.Duration(v.Reminder)*time.Minute) {
		return a.notice("daily-reminder", due.UTC().Truncate(5*time.Minute).Format(time.RFC3339))
	}
	return nil
}
func (a appRequest) scheduleSignals(v dailyRecord, imported bool, now time.Time) error {
	if imported && v.recentWake(now) {
		return a.dailySignal("Wake", now)
	}
	if v.onSignal("Work") || v.onSignal("After work") || v.approvedFocus() && !v.scheduledFocus() {
		// Shifts written by older clients might only have a reminder or no index.
		return a.eachDaily("shift", func(x appItem, shift dailyRecord) error {
			return a.dailySchedule(x.ID, shift, now)
		})
	}
	return nil
}
