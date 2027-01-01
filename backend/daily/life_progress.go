package daily

import (
	"encoding/json"
	"fmt"
	dailymodel "lifeos/backend/daily/model"
	dailyrecords "lifeos/backend/daily/records"
	healthmodel "lifeos/backend/health/model"
	"lifeos/backend/internal/platform"
	systemmodel "lifeos/backend/system/model"
	"net/http"
	"slices"
	"strings"
	"time"
)

func LifeProgress(s *platform.Server, a platform.AppRequest, r *http.Request) (any, error) {
	var in dailymodel.LifeInput
	if e := platform.Decode(r, &in); e != nil {
		return nil, e
	}
	p, loc := systemmodel.MemberLocalTime(a)
	if p.TimeZone == "" {
		var e error
		loc, e = dailymodel.WellbeingZone(s, in.Zone)
		if e != nil {
			return nil, e
		}
	}
	now := time.Now().In(loc)
	if in.Trial != nil {
		return dailyrecords.TrialAPI(s, a, in, now)
	}
	today := dailymodel.LifeKey(now)
	if in.Day == "" {
		in.Day = today
	}
	day, e := time.ParseInLocation(time.DateOnly, in.Day, loc)
	if e != nil || in.Day > today || day.Year() < 1900 {
		return nil, platform.Bad("Choose a date through today")
	}
	if in.Action == "team" && in.Value != "" && a.Restricted {
		return nil, platform.Forbidden
	}
	if in.Action == "team" && in.Value != "" && ((a.App == "health") != (in.Value == "walk")) {
		return nil, platform.Bad("Choose a goal in this app")
	}
	item, lg, e := dailymodel.LifeRead(a)
	if e != nil {
		return nil, e
	}
	if lg.Until < today {
		lg.Mode = "Standard"
	}
	if in.Action == "memory" && (a.App != "daily" || !slices.Contains([]string{"moments", "map", "wrapped"}, in.Tab)) {
		return nil, platform.Forbidden
	}
	if e = dailymodel.LifeApply(&lg, in, now); e != nil {
		return nil, e
	}
	out := platform.Fields{"day": in.Day, "today": today, "health": a.App == "health", "quiet": systemmodel.QuietHoursActive(now, p)}
	extra := 0.
	if lg.Team == "study" && (in.Tab != "moments" && in.Tab != "map" && in.Tab != "wrapped" || in.Action == "hide" || in.Action == "memory") {
		metrics, err := lifeMeasurements(s, a, lg, now, lg.Team)
		if err != nil {
			return nil, err
		}
		extra = metrics.ExtraTeam(lg, today)
	}
	save := func() error {
		data, err := json.Marshal(lg)
		if err != nil {
			return err
		}
		if string(item.Data) != string(data) {
			if _, err = a.Save(item, lg); err != nil {
				return err
			}
		}
		if lg.Team == "" && in.Action != "team" {
			return nil
		}
		contribution, e := a.Personal("life-contribution", "v1")
		if e != nil {
			return e
		}
		if lg.Team == "" {
			if contribution.Version > 0 {
				return a.Erase(contribution.ID, contribution.Version)
			}
			return nil
		}
		c := dailymodel.LifeShare(lg, today)
		c.Amount += extra
		var old dailymodel.LifeContribution
		if contribution.Version > 0 && json.Unmarshal(contribution.Data, &old) == nil && old == c {
			return nil
		}
		_, err = a.Save(contribution, c)
		return err
	}
	if in.Tab == "moments" || in.Tab == "map" || in.Tab == "wrapped" {
		if a.App != "daily" {
			return nil, platform.Forbidden
		}
		if e = lifeMoments(s, a, r, day, lg, in, out); e != nil {
			return nil, e
		}
		if in.Action == "hide" || in.Action == "memory" {
			if e = save(); e != nil {
				return nil, e
			}
		}
		return out, nil
	}
	if in.Tab == "profile" {
		if e = lifeProfile(s, a, lg, today, out); e != nil {
			return nil, e
		}
		metrics, err := lifeMeasurements(s, a, lg, now, "profile")
		if err != nil {
			return nil, err
		}
		out["panels"] = append(out["panels"].([]*dailymodel.LifePanel), metrics.Records(now))
		if in.Action == "pin" || in.Action == "theme" {
			if e = save(); e != nil {
				return nil, e
			}
		}
		return out, nil
	}
	quality := dailyrecords.QualityData{}
	since := now.AddDate(0, 0, -14).UnixMilli()
	var days []healthmodel.HealthDay
	targets := map[string]float64{}
	var focus dailymodel.FocusState
	if m, ok, err := dailymodel.WellbeingSource(s, a, "mind", true); err != nil {
		return nil, err
	} else if ok {
		focus, e = dailymodel.WellbeingFocus(m)
		if e != nil {
			return nil, e
		}
		if focus.Active() {
			out["quiet"] = true
		}
	}
	if a.App == "health" {
		data, err := dailyrecords.HealthPeriod(s, a, healthmodel.HealthInput{Day: today, Zone: loc.String(), Days: 42})
		if err != nil {
			return nil, err
		}
		raw := data.(platform.Fields)
		days = raw["days"].([]healthmodel.HealthDay)
		targets = raw["targets"].(map[string]float64)
		idx := dailyrecords.LifeDayValues(days)
		if in.Tab == "quality" {
			quality.Health(raw["entries"].([]healthmodel.HealthRow), since, now.UnixMilli())
		}
		for _, v := range raw["entries"].([]healthmodel.HealthRow) {
			if v.Entry.Type == "workout" && v.Entry.At.In(loc).Hour() < 12 {
				if d := idx[dailymodel.LifeKey(v.Entry.At.In(loc))]; d != nil {
					d["morning exercise"] += v.Entry.End.Sub(v.Entry.At).Minutes()
				}
			}
			if v.Entry.Type == "meal" {
				if d := idx[dailymodel.LifeKey(v.Entry.At.In(loc))]; d != nil {
					d["meals"]++
				}
			}
		}
		if d, ok, err := dailymodel.WellbeingSource(s, a, "daily", true); err != nil {
			return nil, err
		} else if ok {
			kinds := []string{"completion"}
			if in.Tab == "quality" {
				kinds = append(kinds, "measurement", "activity", "sleep")
			}
			items, r, err := dailyrecords.WellbeingCalendar(d, kinds, false)
			if err != nil {
				return nil, err
			}
			if in.Tab == "quality" {
				quality.Daily(items, r, since, now.UnixMilli())
			}
			for _, v := range r {
				if v.Kind != "completion" {
					continue
				}
				at := time.UnixMilli(v.End).In(loc)
				if n := idx[dailymodel.LifeKey(at)]; n != nil && at.Hour() >= 19 {
					n["windDown"]++
				}
			}
		}
	} else {
		items, records, err := dailyrecords.WellbeingCalendar(a, strings.Fields("preferences usage browser timeline work event appointment shift block plan task completion place budget classification"), true)
		if err != nil {
			return nil, err
		}
		date := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)
		report := dailyrecords.DailyReport(date, 42, records, nil, nil, focus, nil, items)
		for _, d := range report["days"].([]dailymodel.DailyDay) {
			days = append(days, healthmodel.HealthDay{Day: d.Day, Values: d.Values})
		}
		dailyrecords.LifeAddTasks(days, items, records, focus, loc)
		if in.Tab == "quality" {
			quality.Daily(items, records, since, now.UnixMilli())
		}
		gap, next := dailyrecords.LifeFree(now, records)
		out["minutes"], out["next"] = gap, next
		if in.Tab == "progress" {
			picks, err := dailyrecords.LifeFits(s, a, gap, items, records, now)
			if err != nil {
				return nil, err
			}
			out["picks"] = picks
		}
	}
	if len(days) == 0 {
		return nil, platform.Bad("No days available")
	}
	if in.Action == "challenge" && in.Metric != "" {
		if a.App == "health" && !slices.Contains([]string{"steps", "meditation"}, in.Metric) || a.App == "daily" && !slices.Contains([]string{"completed", "screen", "focus"}, in.Metric) {
			return nil, platform.Bad("Choose a habit in this app")
		}
	}
	if in.Tab == "quality" {
		for _, h := range focus.History {
			if h.At >= since && a.App == "daily" {
				quality.Record("focus", "Focus timer", h.At-int64(h.Minutes)*60000, h.At, h.At, float64(h.Minutes))
			}
		}
		out["panels"] = dailyrecords.LifeQuality(quality, days, now, a.App == "health")
	}
	missions := dailyrecords.LifeScores(a.App, days, targets, &lg, today)
	q := lg.Challenge
	if q.Start != "" {
		n, _, _, _ := dailyrecords.LifeQuestInfo(q, days, today)
		if n >= q.Target {
			key := dailymodel.LifeShift(q.Start, q.Days-1)
			if key > today {
				key = today
			}
			// One completion per challenge, even after additional days sync.
			if !strings.HasPrefix(q.Question, "earned/") {
				d := lg.Days[key]
				d.Bonus = max(d.Bonus, 100)
				lg.Days[key] = d
				lg.Challenge.Question = "earned/" + q.Start
			}
		}
	}
	if lg.Mode == "Vacation" || lg.Mode == "Light week" {
		d := lg.Days[today]
		d.Pause = true
		lg.Days[today] = d
	}
	xp, month, active, streak, km, skill := dailymodel.LifeSummary(lg, today)
	out["missions"] = missions
	if in.Tab == "" || in.Tab == "progress" {
		if err := dailyrecords.TrialCard(a, out, days, today); err != nil {
			return nil, err
		}
	}
	out["xp"] = xp
	out["month"] = month
	out["active"] = active
	out["streak"] = streak
	out["goal"] = lg.Goal
	out["mode"] = lg.Mode
	out["theme"] = lg.Theme
	out["earned"] = lg.Days[today].Xp()
	if lg.Season == "On" {
		for i, n := range []int{150, 500, 1000} {
			if dailymodel.LifeUnlock(lg, n) {
				out["reward"] = []string{"Aurora", "Sunset", "Ocean"}[i]
			}
		}
	}
	out["hint"] = "Pick one small win today."
	if streak >= 3 && lg.Goal < 7 {
		out["hint"] = fmt.Sprintf("Three consistent weeks. Try %d days if it fits.", lg.Goal+1)
	} else if lg.Mode != "Standard" {
		out["hint"] = "Your lighter pace is active through " + lg.Until + "."
	}
	// Keep the home card small. Load cross-app detail only on a direct visit.
	if in.Tab == "progress" || in.Tab == "challenges" {
		panels, err := dailyrecords.LifePanels(a, lg, days, today, now, km, month, skill, extra)
		if err != nil {
			return nil, err
		}
		out["panels"] = panels
	} else if in.Tab == "recap" || in.Tab == "lab" {
		if in.Tab == "lab" {
			if a.App == "daily" {
				_, config, err := dailymodel.GetCoach(a)
				if err != nil {
					return nil, err
				}
				if config["share"] == "yes" {
					if b, ok, err := dailymodel.WellbeingSource(s, a, "health", true); err != nil {
						return nil, err
					} else if ok {
						data, err := dailyrecords.HealthPeriod(s, b, healthmodel.HealthInput{Day: today, Zone: loc.String(), Days: 42})
						if err != nil {
							return nil, err
						}
						v := data.(platform.Fields)
						idx := dailyrecords.LifeDayValues(days)
						for _, d := range v["days"].([]healthmodel.HealthDay) {
							if target := idx[d.Day]; target != nil {
								for _, k := range []string{"sleep", "exercise", "protein", "water", "mood", "steps", "kcal", "energy", "meditation"} {
									if n, ok := d.Values[k]; ok {
										target[k] = n
									}
								}
							}
						}
						for _, x := range v["entries"].([]healthmodel.HealthRow) {
							if x.Entry.Type == "workout" && x.Entry.At.In(loc).Hour() < 12 {
								if target := idx[dailymodel.LifeKey(x.Entry.At.In(loc))]; target != nil {
									target["morning exercise"] += x.Entry.End.Sub(x.Entry.At).Minutes()
								}
							}
						}
					}
				}
			}
			idx := dailyrecords.LifeDayValues(days)
			for _, round := range focus.History {
				at := time.UnixMilli(round.At).In(loc)
				if target := idx[dailymodel.LifeKey(at)]; target != nil && target["focus"] > 0 {
					if at.Hour() >= 12 && at.Hour() < 18 {
						target["afternoon focus"] += float64(round.Minutes)
					}
					target["rounds"]++
					target["session length"] = target["focus"] / target["rounds"]
				}
			}
		}
		panels := dailyrecords.LifeReview(lg, days, today, in.Tab)
		if in.Tab == "recap" {
			metrics, err := lifeMeasurements(s, a, lg, now, "recap")
			if err != nil {
				return nil, err
			}
			panels = append([]*dailymodel.LifePanel{metrics.Recap(lg, today)}, panels...)
		}
		out["panels"] = panels
	}
	if e = save(); e != nil {
		return nil, e
	}
	return out, nil
}
