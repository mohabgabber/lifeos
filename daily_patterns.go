package main

import (
	"slices"
	"strconv"
	"time"
)

// Propose a schedule, never an action. Only the member's visible board rows
// and completed focus rounds participate. Never copy a work or session title.
type dailyPattern struct {
	Code     string `json:"code"`
	Kind     string `json:"kind"`
	Routine  string `json:"routine,omitempty"`
	Revision int    `json:"revision,omitempty"`
	Count    int    `json:"count"`
	Days     int    `json:"days"`
	From     string `json:"from"`
	To       string `json:"to"`
	Start    int64  `json:"start"`
	Minutes  int    `json:"minutes"`
	Repeat   string `json:"repeat"`
}

type dailySample struct {
	at      time.Time
	minutes int
}
type dailySamples map[string]dailySample

func weekendDay(d time.Weekday, weekend string) bool {
	if weekend == "fri-sat" {
		return d == time.Friday || d == time.Saturday
	}
	return d == time.Saturday || d == time.Sunday
}

func (samples dailySamples) schedule(date time.Time, weekend string, minimum int) dailyPattern {
	result := dailyPattern{Days: len(samples)}
	if len(samples) < minimum {
		return result
	}
	// Median clock time resists an unusually early or late start. Do not infer
	// overnight regularity by treating adjacent dates as the same observation.
	var times []int
	minute := func(t time.Time) int { return t.Hour()*60 + t.Minute() }
	for _, x := range samples {
		times = append(times, minute(x.at))
	}
	slices.Sort(times)
	center := times[len(times)/2]
	var lengths []int
	var days [7]bool
	var first, last time.Time
	for _, x := range samples {
		if n := minute(x.at) - center; n < -30 || n > 30 {
			continue
		}
		lengths = append(lengths, x.minutes)
		days[x.at.Weekday()] = true
		if first.IsZero() || first.After(x.at) {
			first = x.at
		}
		if last.Before(x.at) {
			last = x.at
		}
	}
	// Two calendar weeks, recent evidence and at least 70% consistency.
	if len(lengths) < minimum || len(lengths)*10 < len(samples)*7 ||
		first.AddDate(0, 0, 7).Format(time.DateOnly) > last.Format(time.DateOnly) || last.Before(date.AddDate(0, 0, -7)) {
		return result
	}
	work, rest := 0, 0
	for d, seen := range days {
		if !seen {
			continue
		}
		if weekendDay(time.Weekday(d), weekend) {
			rest++
		} else {
			work++
		}
	}
	switch {
	case work == 0 && rest == 2:
		result.Repeat = "weekends"
	case rest == 0 && work >= 3:
		result.Repeat = "weekdays"
	case rest == 2 && work >= 4:
		result.Repeat = "daily"
	default:
		return result
	}
	slices.Sort(lengths)
	result.Minutes = lengths[len(lengths)/2]

	for i := 1; i <= 7; i++ {
		day := date.AddDate(0, 0, i)
		if result.Repeat != "daily" && weekendDay(day.Weekday(), weekend) != (result.Repeat == "weekends") {
			continue
		}
		next := time.Date(day.Year(), day.Month(), day.Day(), center/60, center%60, 0, 0, date.Location())
		if minute(next) != center || next.Day() != day.Day() {
			continue
		}
		result.Start = next.UnixMilli()
		result.Count = len(lengths)
		break
	}
	return result
}

func dailyPatterns(date time.Time, count int, items []appItem, records []dailyRecord, focus focusState) []dailyPattern {
	out := []dailyPattern{}
	if count < 8 || len(items) != len(records) {
		return out
	}
	var prefs dailyRecord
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
	groups := map[string]dailySamples{}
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
			groups[id] = dailySamples{}
		}
		x, ok := groups[id][key]
		if !ok || at.Before(x.at) || at.Equal(x.at) && minutes > x.minutes {
			groups[id][key] = dailySample{at, max(1, minutes)}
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
	best := map[string]dailyPattern{}
	for id, g := range groups {
		p := g.schedule(date, prefs.Options["weekend"], minimum)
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
				if _, _, yes := dailyBetween(v, start, start.Add(time.Duration(p.Minutes)*time.Minute)); yes {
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
