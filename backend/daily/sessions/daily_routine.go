package sessions

import (
	"encoding/json"
	"lifeos/backend/activity"
	dailymodel "lifeos/backend/daily/model"
	dailyrecords "lifeos/backend/daily/records"
	"lifeos/backend/internal/platform"
	"slices"
	"strconv"
	"time"
)

func SaveRun(a platform.AppRequest, slot platform.AppItem, v dailyrecords.DailyRecord, now time.Time, cancel bool) error {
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
			log := dailyrecords.DailyRecord{Kind: "completion", Title: v.Title, Start: v.Start, End: v.End, Zone: v.Zone, Source: v.Source, Steps: names, Options: v.Options, Values: map[string]float64{"skipped": float64(len(v.Run.Skipped))}}
			item := platform.AppItem{Kind: "completion", Audience: "private"}
			id, rev := v.Options["routine"], v.Options["planRevision"]
			if len(names) > 0 && id != "" && rev != "" {
				key, e := dailymodel.CompletionKey(a, id, rev)
				if e != nil {
					return e
				}
				item.Parent = key
			}
			if _, e := a.Save(item, log); e != nil {
				return e
			}
			if item.Parent != "" {
				if e := focusAfterCompletion(a, id, rev, time.UnixMilli(v.End), now); e != nil {
					return e
				}
			}
		}
		// Keep the revision monotonic so a delayed tap cannot affect a later run.
		v = dailyrecords.DailyRecord{Kind: "routine-run", Title: "Ended", Zone: v.Zone, Done: true, Options: v.Options}
	}
	if !v.Done && !v.Run.Checked && v.Run.Entered > 0 {
		f := v.Flow[v.Run.Index]
		if f.Profile != "" {
			// A paused, blocked or stale attempt must never fire later when a different
			// device unlocks. Save the check and the timer in the same transaction.
			v.Run.Checked = true
			if !v.Run.Paused && now.UnixMilli()-v.Run.Entered < 5*60000 {
				row, profile, ok, e := dailyrecords.RoutineFocus(a, f)
				if e != nil {
					return e
				}
				if ok {
					var follow *dailymodel.DailyRun
					if f.Advance {
						follow = v.Run
					}
					if e = launchScheduledFocus(a, row, profile, time.UnixMilli(v.Run.Entered), now, follow); e != nil {
						return e
					}
				}
			}
		}
	}
	saved, e := a.Save(slot, v)
	if e != nil {
		return e
	}
	return dailySchedule(a, saved.ID, v, now)
}

func StartRun(a platform.AppRequest, template platform.AppItem, plan dailyrecords.DailyRecord, now, start time.Time, source string, version int) error {
	if plan.Done || len(plan.Steps) == 0 {
		return platform.Bad("Add steps to an active routine first")
	}
	slot, e := a.Personal("routine-run", template.ID)
	if e != nil {
		return e
	}
	var old dailyrecords.DailyRecord
	if slot.Version > 0 {
		if e = json.Unmarshal(slot.Data, &old); e != nil {
			return e
		}
	}
	if slot.Version > 0 && !old.Done || version >= 0 && slot.Version != version {
		if source == "scheduled" || source == "signal" {
			return nil
		}
		return platform.Problem{Code: 409, Text: "Reload the current routine"}
	}
	v := dailyrecords.DailyRecord{Kind: "routine-run", Title: plan.Title, Steps: plan.Steps, Zone: plan.Zone, Start: start.UnixMilli(), End: start.UnixMilli(), Flow: plan.Flow, Options: map[string]string{"routine": template.ID, "planRevision": strconv.Itoa(template.Version)}, Run: &dailymodel.DailyRun{}, Source: source}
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
		if err = activity.Notice(a, "daily-reminder", now.UTC().Truncate(5*time.Minute).Format(time.RFC3339)); err != nil {
			return err
		}
	}
	if len(v.Flow) == 0 {
		for range v.Steps {
			v.Flow = append(v.Flow, dailymodel.DailyStep{Action: "check"})
		}
	}
	v.NextStep(v.Start)
	v.Tick(now.UnixMilli())
	return SaveRun(a, slot, v, now, false)
}
