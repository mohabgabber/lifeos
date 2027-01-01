package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"slices"
	"strconv"
	"time"
)

// Only the opaque item identifier and its next wake time are indexed. The
// shared wall never receives titles, notes, app names or measurements.
func dailyNext(v dailyRecord, now time.Time) time.Time {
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
	if v.autoRoutine() || v.scheduledFocus() {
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
func dailyOccurrence(v dailyRecord, now time.Time, zone *time.Location, lead time.Duration) time.Time {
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
		start, _, ok := dailyOccurs(v, d.AddDate(0, 0, i))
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
func (a appRequest) dailySchedule(id string, v dailyRecord, now time.Time) error {
	if v.Done {
		if e := a.resolveDailyNotices(id); e != nil {
			return e
		}
	}
	if v.Kind != "preferences" && v.Reminder == 0 && dailyTransient(v) {
		return nil
	}
	at := dailyNext(v, now)
	if at.IsZero() {
		_, e := a.tx.ExecContext(a.ctx, "DELETE FROM lifeos_daily_due WHERE item=$1", id)
		return e
	}
	_, e := a.tx.ExecContext(a.ctx, "INSERT INTO lifeos_daily_due(item,due) VALUES($1,$2) ON CONFLICT(item) DO UPDATE SET due=excluded.due", id, at)
	return e
}
func (s *server) dailyWorker(ctx context.Context) {
	timer := time.NewTicker(time.Minute)
	defer timer.Stop()
	for ctx.Err() == nil {
		for i := 0; i < 200; i++ {
			ok, e := s.dailyDue(ctx, time.Now())
			if e != nil {
				if ctx.Err() == nil {
					log.Print("Daily scheduled review deferred")
				}
				break
			}
			if !ok {
				break
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
	}
}
func (s *server) dailyDue(ctx context.Context, now time.Time) (bool, error) {
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return false, e
	}
	defer tx.Rollback()
	var id, owner string
	var due time.Time
	e = tx.QueryRowContext(ctx, `SELECT d.item,i.owner,d.due FROM lifeos_daily_due d JOIN lifeos_item i ON i.app=d.app AND i.id=d.item
 JOIN members m ON m.id=i.owner AND m.active
 LEFT JOIN lifeos_access l ON l.member=i.owner
 LEFT JOIN lifeos_app_policy p ON p.member=i.owner AND p.app=i.app
 WHERE d.due<=$1 AND (m.role='owner' OR coalesce(p.enabled,NOT coalesce(l.restricted,false)))
 ORDER BY d.due LIMIT 1 FOR UPDATE OF i,d SKIP LOCKED`, now).Scan(&id, &owner, &due)
	if errors.Is(e, sql.ErrNoRows) {
		return false, nil
	}
	if e != nil {
		return false, e
	}
	a := appRequest{ctx, tx, appSession{member: member{ID: owner}, App: "daily"}}
	x, e := a.get(id, false)
	if e != nil {
		return false, e
	}
	var v dailyRecord
	if e = json.Unmarshal(x.Data, &v); e != nil {
		return false, e
	}
	if v.Kind == "preferences" {
		loc, e := time.LoadLocation(v.Zone)
		if e != nil {
			return false, e
		}
		day := due.In(loc)
		weekly := v.Options["weeklySummary"] == "yes" && day.Weekday() == time.Sunday
		if v.Options["mode"] != "Passive" && now.Sub(due) < 24*time.Hour && (weekly || v.Options["dailySummary"] == "yes") {
			key := "daily-summary"
			if weekly {
				key = "weekly-summary"
			}
			if e = a.notice(key, day.Format(time.DateOnly)); e != nil {
				return false, e
			}
		}
		if n, err := strconv.Atoi(v.Options["retention"]); err == nil && slices.Contains([]int{30, 90, 180, 365}, n) {
			_, e = tx.ExecContext(ctx, `DELETE FROM lifeos_item WHERE app='daily' AND owner=$1 AND kind IN ('usage','browser','timeline','activity','override','completion') AND changed<$2`, owner, now.In(loc).AddDate(0, 0, -n))
			if e != nil {
				return false, e
			}
		}
	} else if v.Kind == "shift" {
		if e = a.shiftBoundary(v, due, now); e != nil {
			return false, e
		}
		// A lead reminder, start and finish can fall within one polling period.
		if now.Sub(due) < time.Hour {
			now = due
		}
	} else if v.Kind == "routine-run" && v.Run != nil && !v.Done {
		changed, err := a.tickRun(&v, now)
		if err != nil {
			return false, err
		}
		if changed {
			if e = a.saveRun(x, v, now, false); e != nil {
				return false, e
			}
			return true, tx.Commit()
		}
	} else if v.scheduledFocus() && routineDue(v, due) {
		if e = a.beginScheduledFocus(x, v, due, now); e != nil {
			return false, e
		}
	} else if v.autoRoutine() && routineDue(v, due) {
		ok, err := a.automaticRoutinesAllowed("Scheduled")
		if err != nil {
			return false, err
		}
		if ok && now.Sub(due) < time.Hour {
			if err = a.startRun(x, v, now, due, "scheduled", -1); err != nil {
				return false, err
			}
			if err = a.dueNotice(id, due); err != nil {
				return false, err
			}
		}
	} else if now.Sub(due) < time.Hour && !v.Done {
		if e = a.dueNotice(id, due); e != nil {
			return false, e
		}
	}
	// A delayed lead reminder must not skip the actual start that followed it.
	if (v.autoRoutine() || v.scheduledFocus()) && !routineDue(v, due) && now.Sub(due) < time.Hour {
		now = due
	}
	if e = a.dailySchedule(id, v, now); e != nil {
		return false, e
	}
	return true, tx.Commit()
}
