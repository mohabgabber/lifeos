package records

import (
	"encoding/json"
	dailymodel "lifeos/backend/daily/model"
	healthmodel "lifeos/backend/health/model"
	"lifeos/backend/internal/platform"
	"strings"
	"time"
)

func AddNightData(days map[string]map[string]float64, rows []healthmodel.HealthRow, loc *time.Location, exercise string, reps ...int) {
	nights := map[string][]healthmodel.StepSlice{}
	for _, r := range rows {
		e := r.Entry
		at := e.At.In(loc)
		date := dailymodel.LifeKey(at)
		minute := at.Hour()*60 + at.Minute()
		if e.Type == "sleep" {
			if minute < 720 {
				date = dailymodel.LifeShift(date, -1)
				minute += 1440
			}
			if minute < 1080 || !e.End.After(e.At) {
				continue
			}
			if v := days[date]; v != nil {
				nights[date] = append(nights[date], healthmodel.StepSlice{Start: e.At, End: e.End, PerSecond: 1.0 / 3600, Priority: 1, Changed: r.Changed})
				if v["bed"] == 0 || v["bed"] > float64(minute) {
					v["bed"] = float64(minute)
				}
			}
			continue
		}
		d := days[date]
		if d == nil {
			continue
		}
		if e.Type == "meal" {
			for _, p := range e.Meal {
				if p.Minerals["caffeine"] > 0 {
					d["last caffeine"] = max(d["last caffeine"], float64(minute))
				}
			}
		}
		if e.Type == "custom" && e.Name == "Coffee" && e.Value > 0 {
			d["last caffeine"] = max(d["last caffeine"], float64(minute))
		}
		if e.Type == "workout" {
			for _, s := range e.Sets {
				if len(reps) > 0 && reps[0] > 0 && int(s.Reps) != reps[0] {
					continue
				}
				if s.Warmup || s.Timed || strings.HasSuffix(strings.ToLower(s.Exercise), " (assisted)") || s.Reps <= 0 || s.Load <= 0 || !strings.EqualFold(strings.TrimSpace(exercise), strings.TrimSpace(s.Exercise)) {
					continue
				}
				kg := s.Load
				// The stored load is already expressed in kilograms.
				if kg > d["load"] {
					d["load"] = kg
					d["hour"] = float64(at.Hour())
				}
			}
		}
	}
	for date, parts := range nights {
		days[date]["sleep"] = healthmodel.ResolveSteps(parts)
	}
}

// A run belongs to its owning module. No source rows are copied into history.
// Each report is recalculated using the permissions and corrections of today.
func trialData(s *platform.Server, a platform.AppRequest, t dailymodel.Trial, end time.Time) (map[string]map[string]float64, error) {
	loc := end.Location()
	data := map[string]map[string]float64{}
	begin, err := time.ParseInLocation(time.DateOnly, t.BaselineStart(), loc)
	if err != nil {
		return nil, err
	}
	dates := t.Dates(dailymodel.LifeKey(end))
	if len(dates) > 0 && len(dates) == t.Days {
		last, _ := time.ParseInLocation(time.DateOnly, dailymodel.LifeShift(dates[len(dates)-1], 1), loc)
		if last.Before(end) {
			end = last
		}
	}
	count := 0
	for d := begin; !d.After(end); d = d.AddDate(0, 0, 1) {
		data[dailymodel.LifeKey(d)] = map[string]float64{}
		count++
	}
	if count < 1 || count > 366 {
		return nil, platform.Bad("Choose a shorter experiment period")
	}
	_, profile, e := dailymodel.GetCoach(a)
	if e != nil {
		return nil, e
	}
	source := func(name string) (platform.AppRequest, bool, error) {
		if name == a.App {
			return a, true, nil
		}
		if profile["share"] != "yes" {
			return platform.AppRequest{}, false, nil
		}
		return dailymodel.WellbeingSource(s, a, name, true)
	}
	if h, ok, e := source("health"); e != nil {
		return nil, e
	} else if ok {
		raw, err := HealthPeriod(s, h, healthmodel.HealthInput{Day: dailymodel.LifeKey(end), Zone: loc.String(), Days: count})
		if err != nil {
			return nil, err
		}
		board := raw.(platform.Fields)
		for _, d := range board["days"].([]healthmodel.HealthDay) {
			if target := data[d.Day]; target != nil {
				for _, k := range []string{"steps", "exercise", "protein", "water"} {
					if n, found := d.Values[k]; found {
						target[k] = n
					}
				}
			}
		}
		AddNightData(data, board["entries"].([]healthmodel.HealthRow), loc, t.Exercise, t.Target)
	}
	if d, ok, e := source("daily"); e != nil {
		return nil, e
	} else if ok {
		items, records, err := WellbeingCalendar(d, strings.Fields("usage work browser classification preferences reflection"), false)
		if err != nil {
			return nil, err
		}
		var focus dailymodel.FocusState
		if m, ok, err := dailymodel.WellbeingSource(s, d, "mind", true); err != nil {
			return nil, err
		} else if ok {
			focus, err = dailymodel.WellbeingFocus(m)
			if err != nil {
				return nil, err
			}
			focus.EachTrackedSegment(time.Now().UnixMilli(), func(seg dailymodel.TimeSegment) {
				if seg.Mode != "Focus" || seg.Break {
					return
				}
				start := time.UnixMilli(seg.Start).In(loc)
				if v := data[dailymodel.LifeKey(start)]; v != nil && start.Hour() < 12 {
					until := time.Date(start.Year(), start.Month(), start.Day(), 12, 0, 0, 0, loc)
					v["morning focus"] += float64(min(until.UnixMilli(), seg.End)-seg.Start) / 60000
				}
			})
		}
		r := DailyReport(time.Date(end.Year(), end.Month(), end.Day(), 0, 0, 0, 0, loc), count, records, nil, nil, focus, nil, items)
		for _, day := range r["days"].([]dailymodel.DailyDay) {
			if v := data[day.Day]; v != nil {
				for _, k := range []string{"focus", "work", "screen"} {
					if n, found := day.Values[k]; found {
						v[k] = n
					}
				}
			}
		}
		for _, r := range records {
			if r.Kind != "reflection" {
				continue
			}
			at := time.UnixMilli(r.Start).In(loc)
			if v := data[dailymodel.LifeKey(at)]; v != nil && r.Values["energy"] > 0 && at.Hour() < 12 {
				v["energy"] = r.Values["energy"]
			}
		}
		if t.Kind == "social" || t.Kind == "screens" {
			book, err := d.PersonalSnapshot("limit-book", "v1")
			if err != nil {
				return nil, err
			}
			var groups dailymodel.LimitBook
			if book.Version != 0 && json.Unmarshal(book.Data, &groups) != nil {
				return nil, platform.Bad("Check group data")
			}
			social := map[string]bool{}
			for _, g := range groups.Groups {
				if strings.EqualFold(g.Name, "Social media") {
					social[g.ID] = true
				}
			}
			if len(groups.Groups) > 0 {
				for day := begin.UTC().AddDate(0, 0, -1); !day.After(end.AddDate(0, 0, 1)); day = day.AddDate(0, 0, 1) {
					x, err := d.PersonalSnapshot("limit-use", dailymodel.LifeKey(day))
					if err != nil {
						return nil, err
					}
					var intervals []dailymodel.LimitInterval
					if x.Version == 0 || json.Unmarshal(x.Data, &intervals) != nil {
						continue
					}
					for _, i := range intervals {
						if i.Event != "" || i.End <= i.Start {
							continue
						}
						at := time.UnixMilli(i.Start).In(loc)
						if v := data[dailymodel.LifeKey(at)]; v != nil && social[i.Group] && at.Hour() < 12 {
							v["social morning"] = 1
						}
						for _, key := range []string{dailymodel.LifeKey(at), dailymodel.LifeShift(dailymodel.LifeKey(at), -1)} {
							if v := data[key]; v != nil && v["bed"] > 0 {
								base, _ := time.ParseInLocation(time.DateOnly, key, loc)
								sleep := time.Date(base.Year(), base.Month(), base.Day(), 0, int(v["bed"]), 0, 0, loc).UnixMilli()
								if i.Start < sleep && i.End > sleep-3600000 {
									v["screen before bed"] = 1
								}
							}
						}
					}
				}
			}
		}
	}
	return data, nil
}

func TrialAPI(s *platform.Server, a platform.AppRequest, in dailymodel.LifeInput, now time.Time) (any, error) {
	cmd := *in.Trial
	today := dailymodel.LifeKey(now)
	row, err := a.Personal("personal-experiments", "v1")
	if err != nil {
		return nil, err
	}
	var shelf dailymodel.TrialShelf
	if row.Version > 0 {
		if err = json.Unmarshal(row.Data, &shelf); err != nil {
			return nil, err
		}
	}
	if cmd.Op == "preview" {
		if !cmd.Definition.Valid() {
			return nil, platform.Bad("Check your question, exercise and measures")
		}
		t := dailymodel.Trial{TrialDefinition: cmd.Definition, Start: today}
		data, err := trialData(s, a, t, now)
		if err != nil {
			return nil, err
		}
		return platform.Fields{"rows": dailymodel.TrialRows(t, data, today), "today": today}, nil
	}
	if err = shelf.Change(cmd, today); err != nil {
		return nil, err
	}
	out := platform.Fields{"today": today}
	var history []platform.Fields
	var selected *dailymodel.Trial
	finished := 0
	for i := range shelf.Runs {
		v := &shelf.Runs[i]
		status := "Running"
		switch {
		case v.Stopped != "":
			status = "Stopped"
		case v.Complete(today):
			status = "Complete"
			finished++
		case v.Pause != "":
			status = "Paused"
		case v.Start > today:
			status = "Baseline"
		}
		history = append(history, platform.Fields{"id": v.ID, "title": v.Title, "start": v.Start, "status": status})
		if cmd.ID == v.ID || cmd.ID == "" && i == 0 {
			selected = v
			out["status"] = status
		}
	}
	out["runs"] = history
	out["finished"] = finished
	out["goals"] = shelf.Goals
	if cmd.Op == "view" && cmd.ID == "" && (len(history) == 0 || history[0]["status"] == "Complete" || history[0]["status"] == "Stopped") {
		sample, e := trialData(s, a, dailymodel.Trial{Start: dailymodel.LifeShift(today, -14), TrialDefinition: dailymodel.TrialDefinition{Days: 15}}, now)
		if e != nil {
			return nil, e
		}
		out["pattern"] = dailymodel.TrialPattern(sample, today)
	}
	if selected != nil {
		t := *selected
		data, err := trialData(s, a, t, now)
		if err != nil {
			return nil, err
		}
		observations := dailymodel.TrialRows(t, data, today)
		out["trial"] = t.TrialDefinition
		out["id"] = t.ID
		out["start"] = t.Start
		out["rows"] = observations
		out["comparison"] = dailymodel.TrialComparison(observations, today, t.Kind == "training", false)
		if t.Secondary != "" {
			out["secondary"] = dailymodel.TrialComparison(observations, today, t.Kind == "training", true)
		}
		_, out["kept"] = shelf.Goals[dailymodel.TrialKey(t.TrialDefinition)]
	}
	changed := false
	for i := range shelf.Runs {
		v := &shelf.Runs[i]
		if v.Complete(today) && !v.Earned {
			item, log, e := dailymodel.LifeRead(a)
			if e != nil {
				return nil, e
			}
			score := log.Days[today]
			score.ExperimentXP += 100
			log.Days[today] = score
			if _, e = a.Save(item, log); e != nil {
				return nil, e
			}
			v.Earned = true
			changed = true
		}
	}
	if changed || cmd.Op != "" && cmd.Op != "view" {
		if _, err = a.Save(row, shelf); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// The overview reuses its existing measurements. Opening a report requests
// the longer date range and any authorized, related measurements on demand.
func TrialCard(a platform.AppRequest, out platform.Fields, days []healthmodel.HealthDay, today string) error {
	x, e := a.PersonalSnapshot("personal-experiments", "v1")
	if e != nil || x.Version == 0 {
		return e
	}
	var b dailymodel.TrialShelf
	if e = json.Unmarshal(x.Data, &b); e != nil {
		return e
	}
	out["goalsToday"] = b.Goals
	if len(b.Runs) == 0 {
		return nil
	}
	t := b.Runs[0]
	if t.Stopped != "" || t.Earned {
		return nil
	}
	active := t.Dates(today)
	n := 0
	index := LifeDayValues(days)
	for _, k := range active {
		status := dailymodel.TrialStatus(t.TrialDefinition, index[k])
		if val := t.Logs[k].Met; val != "" {
			status = val
		}
		if status == "yes" {
			n++
		}
	}
	label := "Day"
	if t.Pause != "" {
		label = "Paused"
	} else if today < t.Start {
		label = "Baseline"
	} else if t.Complete(today) {
		label = "Review results"
	}
	out["run"] = platform.Fields{"title": t.Title, "status": label, "day": len(active), "days": t.Days, "met": n, "start": t.Start}
	return nil
}
