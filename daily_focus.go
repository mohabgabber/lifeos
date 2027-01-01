package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"
)

func (v dailyRecord) approvedFocus() bool {
	return !v.Done && (v.Kind == "profile" || v.Kind == "rule" && v.Options["approved"] == "yes") && v.Options["autoFocus"] == "yes"
}
func (v dailyRecord) scheduledFocus() bool {
	return v.approvedFocus() && v.Options["focusWhen"] == "Scheduled"
}

func (v dailyRecord) validateFocus() error {
	if v.Kind == "focus-log" {
		return bad("Daily maintains focus history")
	}
	if v.Options["autoFocus"] != "yes" {
		return nil
	}
	if (v.Kind != "profile" && v.Kind != "rule") || v.Start <= 0 || v.End-v.Start < 60000 || v.End-v.Start > 180*60000 || (v.End-v.Start)%60000 != 0 || len(v.Title) > 250 {
		return bad("Use a short profile name and one to 180 whole minutes")
	}
	if n := v.Values["break"]; n < 0 || n > 90 || n != float64(int(n)) {
		return bad("Use a break of one to 90 minutes")
	}
	if pause := v.Options["pauseThrough"]; pause != "" {
		if _, err := time.Parse(time.DateOnly, pause); err != nil {
			return bad("Choose a valid pause end date")
		}
	}
	if days := v.Options["focusDays"]; days != "" {
		last := '0'
		for _, d := range days {
			if d <= last || d > '7' {
				return bad("Choose valid days for automatic focus")
			}
			last = d
		}
	}
	if skip := v.Options["skipBusy"]; skip != "" && skip != "yes" && skip != "no" {
		return bad("Choose whether to skip busy times")
	}
	switch v.Options["focusWhen"] {
	case "Scheduled", "Work", "After work", "Routine", "Completion":
		return v.validateConditions()
	default:
		return bad("Choose a trigger to start focus")
	}
}

// A schedule never issues a grant. Respect the opt-in mode, current member
// policy and PIN protection on both sources, including when no client is open.
func (a appRequest) canScheduleFocus(trigger string) (bool, error) {
	k, e := appProof("daily", a.ID, "source/preferences", "daily.preferences")
	if e != nil {
		return false, e
	}
	item, e := a.get(digest(k), false)
	if errors.Is(e, sql.ErrNoRows) {
		return false, nil
	}
	if e != nil {
		return false, e
	}
	var pref dailyRecord
	if e = json.Unmarshal(item.Data, &pref); e != nil {
		return false, e
	}
	if mode := pref.Options["mode"]; mode != "Proactive" && mode != "Custom" {
		return false, nil
	}
	if key := dailyStartControl(trigger, true); key == "" || !pref.permits(key) {
		return false, nil
	}
	var enabled bool
	e = a.tx.QueryRowContext(a.ctx, `SELECT m.active AND
 (m.role='owner' OR coalesce(p.enabled,NOT coalesce(l.restricted,false)))
 AND EXISTS (SELECT FROM sessions s WHERE s.member=m.id AND s.expires>clock_timestamp() AND ($2::text='' OR s.digest=$2)
 AND NOT EXISTS(SELECT FROM lifeos_app_lock k WHERE k.member=m.id AND k.app IN ('daily','mind')
 AND NOT EXISTS(SELECT FROM lifeos_app_grant g WHERE g.app=k.app AND g.member=m.id AND g.session_key=s.digest AND g.expires>clock_timestamp())))
 FROM members m LEFT JOIN lifeos_access l ON l.member=m.id
 LEFT JOIN lifeos_app_policy p ON p.app='mind' AND p.member=m.id WHERE m.id=$1`, a.ID, a.Session).Scan(&enabled)
	return enabled, e
}

func (a appRequest) beginScheduledFocus(row appItem, v dailyRecord, due, now time.Time) error {
	return a.launchScheduledFocus(row, v, due, now, nil)
}

func (a appRequest) launchScheduledFocus(row appItem, v dailyRecord, due, now time.Time, follow *dailyRun) error {
	if !v.approvedFocus() || v.validateFocus() != nil || now.Before(due) {
		return nil
	}
	ok, e := a.canScheduleFocus(v.Options["focusWhen"])
	if e != nil || !ok {
		return e
	}
	loc, e := time.LoadLocation(v.Zone)
	if e != nil {
		return e
	}
	local := due.In(loc)
	date := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, loc)
	routine := v.Options["focusWhen"] == "Routine"
	occurrence := v
	occurrence.End = occurrence.Start
	if _, _, eligible := dailyOccurs(occurrence, date); !routine && !eligible {
		return nil
	}
	logRow, e := a.personal("focus-log", row.ID)
	if e != nil {
		return e
	}
	var record dailyRecord
	if logRow.Version > 0 {
		if e = json.Unmarshal(logRow.Data, &record); e != nil {
			return e
		}
		if !routine && record.Options["day"] == date.Format(time.DateOnly) {
			return nil
		}
	}
	session := ""
	status := "Too late"
	// Never replace an active or paused session. Never replay a missed day.
	if now.Sub(due) < 5*time.Minute && now.Before(due.Add(time.Duration(v.End-v.Start)*time.Millisecond)) {
		reason, err := a.focusException(v, local)
		if err != nil {
			return err
		}
		if reason != "" {
			status = reason
		} else {
			mind := a
			mind.App = "mind"
			timer, e := mind.personal("timer", "focus")
			if e != nil {
				return e
			}
			state := defaultFocus()
			if timer.Version > 0 {
				if e = json.Unmarshal(timer.Data, &state); e != nil {
					return e
				}
			}
			changed := state.advance(now.UnixMilli(), false)
			if state.active() || state.Phase == "elapsed" {
				status = "Session already active"
			} else {
				before := state.Plan
				plan := state.Plan
				plan.Label = strings.TrimSpace(v.Title)
				plan.Work = int((v.End - v.Start) / 60000)
				plan.Rounds = 1
				if rest := int(v.Values["break"]); rest > 0 {
					plan.Rest = rest
					plan.Long = max(plan.Long, rest)
				}
				plan.Every = 2
				if e = state.change(mindInput{Command: "start", Plan: plan}, due.UnixMilli(), ""); e != nil {
					return e
				}
				session = state.Session
				if follow != nil {
					// Bind to this exact timer, never to a later one with the same label.
					follow.FocusKey = digest("routine:" + session)
					follow.Due = state.End + int64(state.Plan.Rest)*60000
				}
				state.dropSession()
				state.AwaitingJoin = true
				state.Previous = &before
				changed = true
				status = "Timer started"
				if e = a.notice("daily-reminder", due.UTC().Truncate(5*time.Minute).Format(time.RFC3339)); e != nil {
					return e
				}
			}
			if changed {
				if _, e = mind.save(timer, state); e != nil {
					return e
				}
			}
		}
	}
	record.Kind = "focus-log"
	record.Zone = v.Zone
	record.Start = due.UnixMilli()
	record.End = record.Start
	record.Title = status
	record.Source = "Daily"
	previous := record.Options
	record.Options = map[string]string{"profile": row.ID, "day": date.Format(time.DateOnly)}
	if routine && session == "" && previous["session"] != "" {
		// Keep a still-running occurrence joinable when another step is attempted.
		record.Options["session"] = previous["session"]
		record.Options["revision"] = previous["revision"]
	}
	// Keep only an opaque link in the private Daily log. Playback is opt-in on
	// the joining device and requires a matching, unedited profile.
	if session != "" {
		record.Options["session"] = session
		record.Options["revision"] = strconv.Itoa(row.Version)
	}
	record.Steps = append([]string{local.Format("2006-01-02 15:04") + " · " + status}, record.Steps...)
	if len(record.Steps) > 20 {
		record.Steps = record.Steps[:20]
	}
	_, e = a.save(logRow, record)
	return e
}

func (a appRequest) focusSignal(event string, now time.Time) error {
	if event != "Work" && event != "After work" {
		return nil
	}
	for _, kind := range []string{"profile", "rule"} {
		if e := a.eachDaily(kind, func(row appItem, v dailyRecord) error {
			if !v.approvedFocus() || v.Options["focusWhen"] != event {
				return nil
			}
			return a.beginScheduledFocus(row, v, now, now)
		}); e != nil {
			return e
		}
	}
	return nil
}

// Link by ID and revision. An edit or revoked approval invalidates the link,
// even if the routine was already running when the profile changed.
func (a appRequest) routineFocus(f dailyStep) (appItem, dailyRecord, bool, error) {
	var profile dailyRecord
	row, e := a.get(f.Profile, false)
	if errors.Is(e, sql.ErrNoRows) {
		return row, profile, false, nil
	}
	if e != nil {
		return row, profile, false, e
	}
	if !row.Owned || row.Version != f.Revision || (row.Kind != "profile" && row.Kind != "rule") {
		return row, profile, false, nil
	}
	if e = json.Unmarshal(row.Data, &profile); e != nil {
		return row, profile, false, e
	}
	return row, profile, profile.approvedFocus() && profile.Options["focusWhen"] == "Routine" && profile.Options["practice"] == "", nil
}

// A linked routine may continue only after a joined, credited round and
// its break. A lost grant, changed profile or missing timer leaves a manual
// step. Clearing the deadline in that case also consumes the worker wakeup.
func (a appRequest) tickRun(v *dailyRecord, now time.Time) (bool, error) {
	r := v.Run
	at := now.UnixMilli()
	if r == nil || v.Done || r.Paused || r.Due == 0 || r.Due > at {
		return false, nil
	}
	if r.FocusKey == "" {
		return v.tick(at), nil
	}
	key, due := r.FocusKey, r.Due
	r.FocusKey, r.Due = "", 0
	step := v.Flow[r.Index]
	if !step.Advance || at-due >= 5*60000 {
		return true, nil
	}
	if ok, err := a.canScheduleFocus("Routine"); err != nil || !ok {
		return true, err
	}
	if _, _, ok, err := a.routineFocus(step); err != nil || !ok {
		return true, err
	}
	mind := a
	mind.App = "mind"
	timer, err := mind.personal("timer", "focus")
	if err != nil || timer.Version == 0 {
		return true, err
	}
	var state focusState
	if err = json.Unmarshal(timer.Data, &state); err != nil {
		return false, err
	}
	if state.Session == "" || digest("routine:"+state.Session) != key || state.PausedAt != 0 {
		return true, nil
	}
	if state.advance(at, false) {
		if _, err = mind.save(timer, state); err != nil {
			return false, err
		}
		if err = mind.notice("interval", randomID()); err != nil {
			return false, err
		}
	}
	if state.active() || state.Phase == "elapsed" {
		// Mind may have been paused and resumed, moving the deadline.
		r.FocusKey, r.Due = key, state.End
		if state.Phase == "focus" {
			r.Due += int64(state.Plan.Rest) * 60000
		}
		return true, nil
	}
	if state.Phase != "finished" {
		return true, nil
	}
	for _, round := range state.History {
		if round.Session == state.Session && round.Round == 1 {
			r.Index++
			v.nextStep(due)
			v.tick(at)
			break
		}
	}
	return true, nil
}

// The profile's own time zone determines the day. Rules can only narrow
// existing approved triggers. Never include another member's calendar or
// record event details in Mind history.
func (a appRequest) focusException(v dailyRecord, local time.Time) (string, error) {
	if until := v.Options["pauseThrough"]; until != "" && local.Format(time.DateOnly) <= until {
		return "Automatic starts paused", nil
	}
	weekday := 1 + (int(local.Weekday())+6)%7
	if days := v.Options["focusDays"]; days != "" && !strings.Contains(days, strconv.Itoa(weekday)) {
		return "Day excluded", nil
	}
	if v.needsRoutine() {
		if reason, e := a.routineException(v, local); e != nil || reason != "" {
			return reason, e
		}
	}
	var kinds []string
	shift := v.Options["shiftWindow"]
	if v.Options["skipBusy"] == "yes" {
		kinds = append(kinds, "appointment", "event")
	}
	if shift != "" {
		kinds = append(kinds, "shift")
	}
	if len(kinds) == 0 {
		return "", nil
	}
	during := false
	end := local.Add(time.Duration(v.End-v.Start) * time.Millisecond)
	rows, e := a.tx.QueryContext(a.ctx, appItemQuery+" AND i.owner=$2 AND i.kind=ANY($3)", a.App, a.ID, kinds)
	if e != nil {
		return "", e
	}
	defer rows.Close()
	for rows.Next() {
		x, err := a.readItem(rows)
		if err != nil {
			return "", err
		}
		var item dailyRecord
		if err = json.Unmarshal(x.Data, &item); err != nil {
			return "", err
		}
		if item.Done {
			continue
		}
		if x.Kind == "shift" {
			if _, _, active := dailyBetween(item, local, local.Add(time.Millisecond)); active {
				during = true
				if shift == "outside" {
					return "During a shift", nil
				}
			}
			continue
		}
		if _, _, busy := dailyBetween(item, local, end); busy {
			return "Calendar conflict", nil
		}
	}
	if e = rows.Err(); e != nil {
		return "", e
	}
	if shift == "during" && !during {
		return "Outside shift hours", nil
	}
	return "", nil
}
