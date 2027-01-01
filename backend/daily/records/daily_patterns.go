package records

import (
	dailymodel "lifeos/backend/daily/model"
	"lifeos/backend/internal/platform"
	"slices"
	"strconv"
	"time"
)

func DailyPatterns(date time.Time, count int, items []platform.AppItem, records []DailyRecord, focus dailymodel.FocusState) []dailymodel.DailyPattern {
	out := []dailymodel.DailyPattern{}
	if count < 8 || len(items) != len(records) {
		return out
	}
	var prefs DailyRecord
	plans := map[string]int{}
	for i, row := range items {
		if !row.Owned {
			continue
		}
		v := records[i]
		if row.Kind == "preferences" {
			prefs = v
		}
		if row.Kind == "routine" && !v.Done && len(v.Steps) > 0 && v.Options["autoStart"] != "yes" && (v.Repeat == "" || v.Repeat == "none") {
			plans[row.ID] = row.Version
		}
	}
	if prefs.Options["mode"] == "Passive" || prefs.Options["suggestSchedules"] == "no" {
		return out
	}
	minimum, _ := strconv.Atoi(prefs.Options["patternDays"])
	if minimum < 5 || minimum > 14 {
		minimum = 5
	}
	since := date.AddDate(0, 0, -min(28, count-1))
	groups := map[string]dailymodel.DailySamples{}
	observe := func(id string, start, end int64) {
		at := time.UnixMilli(start).In(date.Location())
		if at.Before(since) || !at.Before(date) || end > date.UnixMilli() || end <= start {
			return
		}
		minutes := int((end - start + 30000) / 60000)
		if (id == "shift" || id == "profile") && minutes < 10 || minutes > 960 {
			return
		}
		key := at.Format(time.DateOnly)
		if groups[id] == nil {
			groups[id] = dailymodel.DailySamples{}
		}
		x, ok := groups[id][key]
		if !ok || at.Before(x.At) || at.Equal(x.At) && minutes > x.Minutes {
			groups[id][key] = dailymodel.DailySample{At: at, Minutes: max(1, minutes)}
		}
	}
	for i, v := range records {
		if !items[i].Owned || v.Shared {
			continue
		}
		switch v.Kind {
		case "work":
			observe("shift", v.Start, v.End)
		case "completion":
			id := v.Options["routine"]
			if rev := plans[id]; rev > 0 && v.Source == "manual" && items[i].Parent != "" && v.Options["planRevision"] == strconv.Itoa(rev) {
				observe("routine/"+id, v.Start, v.End)
			}
		}
	}
	for _, r := range focus.History {
		if r.Minutes > 0 && r.Minutes <= 180 {
			observe("profile", r.At-int64(r.Minutes)*60000, r.At)
		}
	}
	best := map[string]dailymodel.DailyPattern{}
	for id, g := range groups {
		p := g.Schedule(date, prefs.Options["weekend"], minimum)
		if p.Count == 0 {
			continue
		}
		p.From = since.Format(time.DateOnly)
		p.To = date.AddDate(0, 0, -1).Format(time.DateOnly)
		p.Kind = id
		if id != "profile" && id != "shift" {
			p.Kind = "routine"
			p.Routine = id[len("routine/"):]
			p.Revision = plans[p.Routine]
		}
		p.Code = "schedule-" + p.Kind
		if slices.Contains(prefs.Steps, p.Code) || prefs.Options["dismiss/"+p.Code] == date.Format(time.DateOnly) {
			continue
		}
		old := best[p.Kind]
		if old.Count < p.Count || old.Count == p.Count && old.Routine > p.Routine {
			best[p.Kind] = p
		}
	}
	for _, kind := range []string{"routine", "shift", "profile"} {
		p, ok := best[kind]
		if !ok {
			continue
		}
		if kind != "routine" {
			start := time.UnixMilli(p.Start)
			duplicate := false
			for i, v := range records {
				if !items[i].Owned || v.Done || v.Kind != kind && !(kind == "profile" && v.Kind == "rule") {
					continue
				}
				if kind == "profile" && v.Options["focusWhen"] != "Scheduled" {
					continue
				}
				if _, _, yes := DailyBetween(v, start, start.Add(time.Duration(p.Minutes)*time.Minute)); yes {
					duplicate = true
					break
				}
			}
			if duplicate {
				continue
			}
		}
		out = append(out, p)
	}
	return out
}
