package sessions

import (
	"encoding/json"
	"lifeos/backend/activity"
	dailymodel "lifeos/backend/daily/model"
	dailyrecords "lifeos/backend/daily/records"
	"lifeos/backend/internal/platform"
	"strconv"
	"strings"
	"time"
)

func beginScheduledFocus(a platform.AppRequest, row platform.AppItem, v dailyrecords.DailyRecord, due, now time.Time) error {
	return launchScheduledFocus(a, row, v, due, now, nil)
}

func launchScheduledFocus(a platform.AppRequest, row platform.AppItem, v dailyrecords.DailyRecord, due, now time.Time, follow *dailymodel.DailyRun) error {
	if !v.ApprovedFocus() || v.ValidateFocus() != nil || now.Before(due) {
		return nil
	}
	ok, e := dailyrecords.CanScheduleFocus(a, v.Options["focusWhen"])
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
	if _, _, eligible := dailyrecords.DailyOccurs(occurrence, date); !routine && !eligible {
		return nil
	}
	logRow, e := a.Personal("focus-log", row.ID)
	if e != nil {
		return e
	}
	var record dailyrecords.DailyRecord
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
		reason, err := dailyrecords.FocusException(a, v, local)
		if err != nil {
			return err
		}
		if reason != "" {
			status = reason
		} else {
			mind := a
			mind.App = "mind"
			timer, e := mind.Personal("timer", "focus")
			if e != nil {
				return e
			}
			state := dailymodel.DefaultFocus()
			if timer.Version > 0 {
				if e = json.Unmarshal(timer.Data, &state); e != nil {
					return e
				}
			}
			changed := state.Advance(now.UnixMilli(), false)
			if state.Active() || state.Phase == "elapsed" {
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
				if e = state.Change(dailymodel.MindInput{Command: "start", Plan: plan}, due.UnixMilli(), ""); e != nil {
					return e
				}
				session = state.Session
				if follow != nil {
					// Bind to this exact timer, never to a later one with the same label.
					follow.FocusKey = platform.Digest("routine:" + session)
					follow.Due = state.End + int64(state.Plan.Rest)*60000
				}
				state.DropSession()
				state.AwaitingJoin = true
				state.Previous = &before
				changed = true
				status = "Timer started"
				if e = activity.Notice(a, "daily-reminder", due.UTC().Truncate(5*time.Minute).Format(time.RFC3339)); e != nil {
					return e
				}
			}
			if changed {
				if _, e = mind.Save(timer, state); e != nil {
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
	_, e = a.Save(logRow, record)
	return e
}

func focusSignal(a platform.AppRequest, event string, now time.Time) error {
	if event != "Work" && event != "After work" {
		return nil
	}
	for _, kind := range []string{"profile", "rule"} {
		if e := dailyrecords.EachDaily(a, kind, func(row platform.AppItem, v dailyrecords.DailyRecord) error {
			if !v.ApprovedFocus() || v.Options["focusWhen"] != event {
				return nil
			}
			return beginScheduledFocus(a, row, v, now, now)
		}); e != nil {
			return e
		}
	}
	return nil
}

// A linked routine may continue only after a joined, credited round and
// its break. A lost grant, changed profile or missing timer leaves a manual
// step. Clearing the deadline in that case also consumes the worker wakeup.
func TickRun(a platform.AppRequest, v *dailyrecords.DailyRecord, now time.Time) (bool, error) {
	r := v.Run
	at := now.UnixMilli()
	if r == nil || v.Done || r.Paused || r.Due == 0 || r.Due > at {
		return false, nil
	}
	if r.FocusKey == "" {
		return v.Tick(at), nil
	}
	key, due := r.FocusKey, r.Due
	r.FocusKey, r.Due = "", 0
	step := v.Flow[r.Index]
	if !step.Advance || at-due >= 5*60000 {
		return true, nil
	}
	if ok, err := dailyrecords.CanScheduleFocus(a, "Routine"); err != nil || !ok {
		return true, err
	}
	if _, _, ok, err := dailyrecords.RoutineFocus(a, step); err != nil || !ok {
		return true, err
	}
	mind := a
	mind.App = "mind"
	timer, err := mind.Personal("timer", "focus")
	if err != nil || timer.Version == 0 {
		return true, err
	}
	var state dailymodel.FocusState
	if err = json.Unmarshal(timer.Data, &state); err != nil {
		return false, err
	}
	if state.Session == "" || platform.Digest("routine:"+state.Session) != key || state.PausedAt != 0 {
		return true, nil
	}
	if state.Advance(at, false) {
		if _, err = mind.Save(timer, state); err != nil {
			return false, err
		}
		if err = activity.Notice(mind, "interval", platform.RandomID()); err != nil {
			return false, err
		}
	}
	if state.Active() || state.Phase == "elapsed" {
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
			v.NextStep(due)
			v.Tick(at)
			break
		}
	}
	return true, nil
}
