package sessions

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	activitypkg "lifeos/backend/activity"
	dailymodel "lifeos/backend/daily/model"
	dailyrecords "lifeos/backend/daily/records"
	"lifeos/backend/internal/platform"
	profilemodel "lifeos/backend/profile/model"
	"slices"
	"time"
)

func DailyApply(a platform.AppRequest, access dailymodel.DailyAccess, c dailyrecords.DailyChange) error {
	if !dailymodel.DailyKey.MatchString(c.Token) || len(c.ID) > 150 || c.Version < 0 {
		return platform.Bad("Choose a valid change identifier")
	}
	k, e := platform.AppProof("daily", a.ID, "mutation", c.Token)
	if e != nil {
		return e
	}
	n, e := a.Tx.ExecContext(a.Ctx, "INSERT INTO lifeos_daily_mutation(member,proof) VALUES($1,$2) ON CONFLICT DO NOTHING", a.ID, platform.Digest(k))
	if e != nil {
		return e
	}
	if count, _ := n.RowsAffected(); count == 0 {
		return nil
	}
	v := c.Entry
	// Skip historical imports without failing newer samples in the same batch.
	if c.External != "" && c.ID == "" && !c.Remove && v.Start > 0 {
		scope := ""
		switch v.Kind {
		case "browser", "usage":
			scope = "browser"
		case "place":
			scope = "routes"
		case "activity", "sleep", "measurement":
			scope = "wellbeing"
		case "event":
			scope = "planning"
		case "timeline", "completion":
			scope = "time"
		}
		if scope != "" {
			cutoff, err := profilemodel.PrivacyCutoff(a, scope)
			if err != nil {
				return err
			}
			if v.Start <= cutoff {
				return nil
			}
		}
	}
	x := platform.AppItem{Kind: v.Kind, Audience: "private"}
	if c.ID != "" {
		x, e = a.Get(c.ID, true)
		if errors.Is(e, sql.ErrNoRows) {
			return platform.Missing
		}
		if e != nil {
			return e
		}
		if !x.Owned || x.Kind == "subscription" || x.Kind == "routine-run" || x.Kind == "focus-log" {
			return platform.Missing
		}
		if _, ok := access[dailymodel.DailyScope(x.Kind)]; !ok {
			return platform.Forbidden
		}
		if x.Version != c.Version {
			return platform.Problem{Code: 409, Text: "This entry changed elsewhere. Your edit remains on this device."}
		}
		if c.Remove {
			if e := dailymodel.InvalidateBriefs(a); e != nil {
				return e
			}
			if x.Kind == "profile" || x.Kind == "rule" {
				logRow, err := a.Personal("focus-log", x.ID)
				if err != nil {
					return err
				}
				if logRow.Version > 0 {
					if err = a.Erase(logRow.ID, logRow.Version); err != nil {
						return err
					}
				}
			}
			if x.Kind == "routine" {
				slot, err := a.Personal("routine-run", x.ID)
				if err != nil {
					return err
				}
				if slot.Version > 0 {
					if err = a.Erase(slot.ID, slot.Version); err != nil {
						return err
					}
				}
			}
			if err := activitypkg.ResolveDailyNotices(a, x.ID); err != nil {
				return err
			}
			return a.Erase(x.ID, x.Version)
		}
		if x.Kind != v.Kind {
			return platform.Bad("Keep the original entry type")
		}
		if x.Kind == "completion" && x.Parent != "" {
			var prior dailyrecords.DailyRecord
			if e = json.Unmarshal(x.Data, &prior); e != nil {
				return e
			}
			if v.End != prior.End {
				return platform.Bad("Keep the original routine completion time")
			}
		}
	} else if c.Remove || c.Version != 0 {
		return platform.Bad("Choose an existing record")
	}
	if e = dailyrecords.ValidateRecipeLinks(a.ID, v); e != nil {
		return e
	}
	if e = v.Validate(); e != nil {
		return e
	}
	if _, ok := access[dailymodel.DailyScope(v.Kind)]; !ok {
		return platform.Forbidden
	}
	if v.ApprovedFocus() && v.NeedsRoutine() {
		if ok, err := dailyrecords.FocusRoutineCurrent(a, v); err != nil {
			return err
		} else if !ok {
			return platform.Bad("Select the current version of your own active routine")
		}
	}
	for _, step := range v.Flow {
		if step.Profile == "" {
			continue
		}
		if _, ok := access["mind"]; !ok {
			return platform.Bad("Unlock Mind before saving linked focus steps")
		}
		if _, _, ok, e := dailyrecords.RoutineFocus(a, step); e != nil {
			return e
		} else if !ok {
			return platform.Bad("Choose the current approved routine profile or unlink the step")
		}
	}
	if v.Kind == "preferences" && c.ID == "" {
		c.External = "daily.preferences"
	}
	if c.External != "" {
		if c.ID != "" || !dailymodel.DailyKey.MatchString(c.External) || !slices.Contains([]string{"preferences", "place", "usage", "browser", "activity", "sleep", "measurement", "timeline", "completion", "event", "classification", "budget", "suggestion"}, v.Kind) {
			return platform.Bad("Invalid import identifier")
		}
		if v.Shared {
			return platform.Bad("Imported items stay private")
		}
		k, err := platform.AppProof("daily", a.ID, "source/"+v.Kind, c.External)
		if err != nil {
			return err
		}
		id := platform.Digest(k)
		current, err := a.Get(id, true)
		if errors.Is(err, sql.ErrNoRows) {
			x.ID = id
		} else if err != nil {
			return err
		} else {
			if !current.Owned || current.Kind != v.Kind {
				return platform.Missing
			}
			var old dailyrecords.DailyRecord
			if err = json.Unmarshal(current.Data, &old); err != nil {
				return err
			}
			if old.Options["corrected"] == "yes" {
				return nil
			}
			if old.Kind == "preferences" {
				return platform.Problem{Code: 409, Text: "Settings changed on another device. Review the pending update."}
			}
			if (old.Kind == "browser" || old.Kind == "usage") && old.End > v.End {
				// Day summaries are cumulative snapshots, not deltas. An older
				// in-flight tab or background callback cannot replace a newer one.
				return nil
			}
			if old.Source != v.Source || old.Shared {
				return nil
			}
			raw, _ := json.Marshal(v)
			if bytes.Equal(current.Data, raw) {
				return nil
			}
			x = current
		}
	} else if c.ID != "" && slices.Contains([]string{"usage", "activity", "sleep", "measurement", "timeline", "event"}, v.Kind) {
		if v.Options == nil {
			v.Options = map[string]string{}
		}
		v.Options["corrected"] = "yes"
	}
	x.Audience = "private"
	if v.Shared {
		x.Audience = "household"
	}
	saved, e := a.Save(x, v)
	if e != nil {
		return e
	}
	now := time.Now()
	if e = dailySchedule(a, saved.ID, v, now); e != nil {
		return e
	}
	if v.Kind == "shift" && c.ID == "" && !v.Done && v.Start <= now.UnixMilli() && now.UnixMilli() < min(v.End, v.Start+60000) {
		return DailySignal(a, "Work", now)
	}
	return scheduleSignals(a, v, c.External != "", now)
}
