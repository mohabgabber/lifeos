package records

import (
	"database/sql"
	"encoding/json"
	"errors"
	dailymodel "lifeos/backend/daily/model"
	"lifeos/backend/internal/platform"
	"slices"
	"strings"
	"time"
)

func (v DailyRecord) AutoRoutine() bool {
	return v.Kind == "routine" && !v.Done && v.Options["autoStart"] == "yes" && v.Options["trigger"] == "Scheduled" && len(v.Steps) > 0 && v.Start > 0
}

func (v DailyRecord) checkRoutine() error {
	if v.Run != nil || v.Kind == "routine-run" || v.Kind != "routine" && len(v.Flow) != 0 {
		return platform.Bad("Only Daily can change a running routine")
	}
	if v.Kind != "routine" {
		return nil
	}
	if len(v.Flow) > 0 && len(v.Flow) != len(v.Steps) {
		return platform.Bad("Match each routine step to its controls")
	}
	if v.Options["autoStart"] == "yes" && (!slices.Contains([]string{"Scheduled", "Wake", "Work", "After work"}, v.Options["trigger"]) || len(v.Steps) == 0 || v.Start <= 0) {
		return platform.Bad("Choose a schedule and add a step first")
	}
	for i, f := range v.Flow {
		if f.Advance && (f.Profile == "" || f.Seconds != 0) {
			return platform.Bad("Link a focus profile to continue after the break")
		}
		if f.Profile != "" || f.Revision != 0 {
			if f.Action != "focus" || f.Optional || !dailymodel.DailyKey.MatchString(f.Profile) || f.Revision <= 0 {
				return platform.Bad("Choose an approved profile for a required focus step")
			}
		}
		if strings.TrimSpace(v.Steps[i]) == "" || !slices.Contains([]string{"check", "timer", "water", "focus", "planner", "music"}, f.Action) || f.Seconds < 0 || f.Seconds > 86400 || f.Action == "timer" && f.Seconds == 0 {
			return platform.Bad("Choose a valid step name, action and timer")
		}
	}
	return nil
}

func (v *DailyRecord) NextStep(at int64) {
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

func (v *DailyRecord) Tick(at int64) bool {
	r := v.Run
	changed := false
	for !v.Done && !r.Paused && r.Due > 0 && r.Due <= at && v.Flow[r.Index].Action == "timer" {
		r.Index++
		v.NextStep(r.Due)
		changed = true
	}
	return changed
}

func (v *DailyRecord) Step(command string, at int64) error {
	r := v.Run
	if r == nil || v.Done {
		return platform.Problem{Code: 409, Text: "This routine has already ended"}
	}
	if command == "cancel" {
		v.Done = true
		v.End = max(v.Start, at)
		return nil
	}
	if command == "tick" {
		v.Tick(at)
		return nil
	}
	if v.Tick(at) {
		return platform.Problem{Code: 409, Text: "The timer advanced. Refresh the routine."}
	}
	switch command {
	case "pause":
		if r.Paused {
			return platform.Bad("Already paused")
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
			return platform.Bad("Already running")
		}
		r.Paused = false
		if r.Left > 0 {
			r.Due = at + r.Left
			r.Left = 0
		}
	case "skip", "next":
		if r.Paused {
			return platform.Bad("Resume the routine first")
		}
		action := v.Flow[r.Index]
		if command == "skip" {
			if !action.Optional {
				return platform.Bad("This step is required")
			}
			r.Skipped = append(r.Skipped, r.Index)
		} else if action.Action == "timer" && r.Due > at {
			return platform.Bad("This timer is still running")
		}
		r.Index++
		v.NextStep(at)
	default:
		return platform.Bad("Unknown routine action")
	}
	return nil
}

func AutomaticRoutinesAllowed(a platform.AppRequest, trigger string) (bool, error) {
	control := dailymodel.DailyStartControl(trigger, false)
	if control == "" {
		return false, nil
	}
	k, e := platform.AppProof("daily", a.ID, "source/preferences", "daily.preferences")
	if e != nil {
		return false, e
	}
	x, e := a.Get(platform.Digest(k), false)
	if errors.Is(e, sql.ErrNoRows) {
		return true, nil
	}
	if e != nil {
		return false, e
	}
	var prefs DailyRecord
	if e = json.Unmarshal(x.Data, &prefs); e != nil {
		return false, e
	}
	return prefs.Permits(control), nil
}

func RoutineDue(v DailyRecord, due time.Time) bool {
	zone, e := time.LoadLocation(v.Zone)
	return e == nil && dailyOccurrence(v, due.Add(-time.Millisecond).In(zone), zone, 0).Equal(due)
}
