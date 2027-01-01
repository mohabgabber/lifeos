package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"
)

// The legacy list of step names remains readable on older clients. Timing and
// shortcuts are explicit per step and never inferred from the name.
type dailyStep struct {
	Advance  bool   `json:"advance,omitempty"`
	Profile  string `json:"profile,omitempty"`
	Revision int    `json:"revision,omitempty"`
	Action   string `json:"action"`
	Seconds  int    `json:"seconds"`
	Optional bool   `json:"optional"`
}
type dailyRun struct {
	FocusKey string `json:"focusKey,omitempty"`
	Entered  int64  `json:"entered,omitempty"`
	Checked  bool   `json:"checked,omitempty"`
	Index    int    `json:"index"`
	Due      int64  `json:"due"`
	Left     int64  `json:"left"`
	Paused   bool   `json:"paused"`
	Skipped  []int  `json:"skipped,omitempty"`
}

func (v dailyRecord) autoRoutine() bool {
	return v.Kind == "routine" && !v.Done && v.Options["autoStart"] == "yes" && v.Options["trigger"] == "Scheduled" && len(v.Steps) > 0 && v.Start > 0
}
func (v dailyRecord) checkRoutine() error {
	if v.Run != nil || v.Kind == "routine-run" || v.Kind != "routine" && len(v.Flow) != 0 {
		return bad("Only Daily can change a running routine")
	}
	if v.Kind != "routine" {
		return nil
	}
	if len(v.Flow) > 0 && len(v.Flow) != len(v.Steps) {
		return bad("Match each routine step to its controls")
	}
	if v.Options["autoStart"] == "yes" && (!slices.Contains([]string{"Scheduled", "Wake", "Work", "After work"}, v.Options["trigger"]) || len(v.Steps) == 0 || v.Start <= 0) {
		return bad("Choose a schedule and add a step first")
	}
	for i, f := range v.Flow {
		if f.Advance && (f.Profile == "" || f.Seconds != 0) {
			return bad("Link a focus profile to continue after the break")
		}
		if f.Profile != "" || f.Revision != 0 {
			if f.Action != "focus" || f.Optional || !dailyKey.MatchString(f.Profile) || f.Revision <= 0 {
				return bad("Choose an approved profile for a required focus step")
			}
		}
		if strings.TrimSpace(v.Steps[i]) == "" || !slices.Contains([]string{"check", "timer", "water", "focus", "planner", "music"}, f.Action) || f.Seconds < 0 || f.Seconds > 86400 || f.Action == "timer" && f.Seconds == 0 {
			return bad("Choose a valid step name, action and timer")
		}
	}
	return nil
}

func (v *dailyRecord) nextStep(at int64) {
	r := v.Run
	r.FocusKey = ""
	r.Entered = at
	r.Checked = false
	r.Left = 0
	r.Due = 0
	r.Paused = false
	if r.Index >= len(v.Steps) {
		v.Done = true
		v.End = max(v.Start, at)
		return
	}
	if n := v.Flow[r.Index].Seconds; n > 0 {
		r.Due = at + int64(n)*1000
	}
}
func (v *dailyRecord) tick(at int64) bool {
	r := v.Run
	changed := false
	for !v.Done && !r.Paused && r.Due > 0 && r.Due <= at && v.Flow[r.Index].Action == "timer" {
		r.Index++
		v.nextStep(r.Due)
		changed = true
	}
	return changed
}
func (v *dailyRecord) step(command string, at int64) error {
	r := v.Run
	if r == nil || v.Done {
		return problem{409, "This routine has already ended"}
	}
	if command == "cancel" {
		v.Done = true
		v.End = max(v.Start, at)
		return nil
	}
	if command == "tick" {
		v.tick(at)
		return nil
	}
	if v.tick(at) {
		return problem{409, "The timer advanced. Refresh the routine."}
	}
	switch command {
	case "pause":
		if r.Paused {
			return bad("Already paused")
		}
		r.Paused = true
		if r.FocusKey != "" {
			// A routine pause does not pause Mind. Resume manually so an
			// expired timer can never start another step after the pause.
			r.FocusKey, r.Due = "", 0
		}
		if r.Due > 0 {
			r.Left = max(0, r.Due-at)
			r.Due = 0
		}
	case "resume":
		if !r.Paused {
			return bad("Already running")
		}
		r.Paused = false
		if r.Left > 0 {
			r.Due = at + r.Left
			r.Left = 0
		}
	case "skip", "next":
		if r.Paused {
			return bad("Resume the routine first")
		}
		action := v.Flow[r.Index]
		if command == "skip" {
			if !action.Optional {
				return bad("This step is required")
			}
			r.Skipped = append(r.Skipped, r.Index)
		} else if action.Action == "timer" && r.Due > at {
			return bad("This timer is still running")
		}
		r.Index++
		v.nextStep(at)
	default:
		return bad("Unknown routine action")
	}
	return nil
}

func (a appRequest) saveRun(slot appItem, v dailyRecord, now time.Time, cancel bool) error {
	if v.Done {
		if !cancel {
			// A timed interval is elapsed time, never evidence of exercise, sleep,
			// medication or another action. Only explicit shortcuts write other logs.
			names := []string{}
			for i, name := range v.Steps {
				if !slices.Contains(v.Run.Skipped, i) {
					names = append(names, name)
				}
			}
			log := dailyRecord{Kind: "completion", Title: v.Title, Start: v.Start, End: v.End, Zone: v.Zone, Source: v.Source, Steps: names, Options: v.Options, Values: map[string]float64{"skipped": float64(len(v.Run.Skipped))}}
			item := appItem{Kind: "completion", Audience: "private"}
			id, rev := v.Options["routine"], v.Options["planRevision"]
			if len(names) > 0 && id != "" && rev != "" {
				key, e := a.completionKey(id, rev)
				if e != nil {
					return e
				}
				item.Parent = key
			}
			if _, e := a.save(item, log); e != nil {
				return e
			}
			if item.Parent != "" {
				if e := a.focusAfterCompletion(id, rev, time.UnixMilli(v.End), now); e != nil {
					return e
				}
			}
		}
		// Keep the revision monotonic so a delayed tap cannot affect a later run.
		v = dailyRecord{Kind: "routine-run", Title: "Ended", Zone: v.Zone, Done: true, Options: v.Options}
	}
	if !v.Done && !v.Run.Checked && v.Run.Entered > 0 {
		f := v.Flow[v.Run.Index]
		if f.Profile != "" {
			// A paused, blocked or stale attempt must never fire later when a different
			// device unlocks. Save the check and the timer in the same transaction.
			v.Run.Checked = true
			if !v.Run.Paused && now.UnixMilli()-v.Run.Entered < 5*60000 {
				row, profile, ok, e := a.routineFocus(f)
				if e != nil {
					return e
				}
				if ok {
					var follow *dailyRun
					if f.Advance {
						follow = v.Run
					}
					if e = a.launchScheduledFocus(row, profile, time.UnixMilli(v.Run.Entered), now, follow); e != nil {
						return e
					}
				}
			}
		}
	}
	saved, e := a.save(slot, v)
	if e != nil {
		return e
	}
	return a.dailySchedule(saved.ID, v, now)
}
func (a appRequest) startRun(template appItem, plan dailyRecord, now, start time.Time, source string, version int) error {
	if plan.Done || len(plan.Steps) == 0 {
		return bad("Add steps to an active routine first")
	}
	slot, e := a.personal("routine-run", template.ID)
	if e != nil {
		return e
	}
	var old dailyRecord
	if slot.Version > 0 {
		if e = json.Unmarshal(slot.Data, &old); e != nil {
			return e
		}
	}
	if slot.Version > 0 && !old.Done || version >= 0 && slot.Version != version {
		if source == "scheduled" || source == "signal" {
			return nil
		}
		return problem{409, "Reload the current routine"}
	}
	v := dailyRecord{Kind: "routine-run", Title: plan.Title, Steps: plan.Steps, Zone: plan.Zone, Start: start.UnixMilli(), End: start.UnixMilli(), Flow: plan.Flow, Options: map[string]string{"routine": template.ID, "planRevision": strconv.Itoa(template.Version)}, Run: &dailyRun{}, Source: source}
	if last := old.Options["lastAutomatic"]; last != "" {
		v.Options["lastAutomatic"] = last
	}
	if source == "signal" {
		loc, err := time.LoadLocation(plan.Zone)
		if err != nil {
			return err
		}
		key := now.In(loc).Format(time.DateOnly)
		if key == v.Options["lastAutomatic"] {
			return nil
		}
		v.Options["lastAutomatic"] = key
		if err = a.notice("daily-reminder", now.UTC().Truncate(5*time.Minute).Format(time.RFC3339)); err != nil {
			return err
		}
	}
	if len(v.Flow) == 0 {
		for range v.Steps {
			v.Flow = append(v.Flow, dailyStep{Action: "check"})
		}
	}
	v.nextStep(v.Start)
	v.tick(now.UnixMilli())
	return a.saveRun(slot, v, now, false)
}
func (a appRequest) routineCommand(in dailyInput, now time.Time) error {
	x, e := a.get(in.ID, true)
	if errors.Is(e, sql.ErrNoRows) {
		return missing
	}
	if e != nil {
		return e
	}
	if x.Kind != "routine" || !x.Owned {
		return missing
	}
	if in.Command == "start" {
		if x.Version != in.PlanVersion {
			return problem{409, "This routine changed. Refresh it first."}
		}
		var plan dailyRecord
		if e = json.Unmarshal(x.Data, &plan); e != nil {
			return e
		}
		return a.startRun(x, plan, now, now, "manual", in.Version)
	}
	slot, e := a.personal("routine-run", x.ID)
	if e != nil {
		return e
	}
	if slot.Version == 0 || slot.Version != in.Version {
		return problem{409, "Routine changed on another device. Refresh it first."}
	}
	var v dailyRecord
	if e = json.Unmarshal(slot.Data, &v); e != nil {
		return e
	}
	if v.Run == nil || v.Done {
		return problem{409, "This routine has ended"}
	}
	if in.Command == "tick" {
		changed, err := a.tickRun(&v, now)
		if err != nil || !changed {
			return err
		}
		return a.saveRun(slot, v, now, false)
	}
	if e = v.step(in.Command, now.UnixMilli()); e != nil {
		return e
	}
	return a.saveRun(slot, v, now, in.Command == "cancel")
}

func (a appRequest) automaticRoutinesAllowed(trigger string) (bool, error) {
	control := dailyStartControl(trigger, false)
	if control == "" {
		return false, nil
	}
	k, e := appProof("daily", a.ID, "source/preferences", "daily.preferences")
	if e != nil {
		return false, e
	}
	x, e := a.get(digest(k), false)
	if errors.Is(e, sql.ErrNoRows) {
		return true, nil
	}
	if e != nil {
		return false, e
	}
	var prefs dailyRecord
	if e = json.Unmarshal(x.Data, &prefs); e != nil {
		return false, e
	}
	return prefs.permits(control), nil
}
func routineDue(v dailyRecord, due time.Time) bool {
	zone, e := time.LoadLocation(v.Zone)
	return e == nil && dailyOccurrence(v, due.Add(-time.Millisecond).In(zone), zone, 0).Equal(due)
}
