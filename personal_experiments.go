package main

import (
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"
)

type trialDefinition struct {
	Title, Kind, Metric, Secondary, Exercise string
	Days, Baseline, Target                   int
}
type trialCheck struct {
	Met    string
	Energy int
	Note   string
}
type trial struct {
	trialDefinition
	ID, Start, Pause, Stopped string
	Excluded                  map[string]bool
	Logs                      map[string]trialCheck
	Earned                    bool
}
type trialShelf struct {
	Runs  []trial
	Goals map[string]trialDefinition
}
type trialCommand struct {
	Op, ID, Date string
	Definition   trialDefinition
	Check        trialCheck
	Expected     *trialCheck
}
type trialDay struct {
	Date, Status  string
	Before        bool
	Value, Second *float64
	Check         trialCheck
}

func trialKey(t trialDefinition) string {
	if t.Kind == "custom" {
		return t.Title
	}
	return t.Kind
}
func (t trialDefinition) valid() bool {
	return len(strings.TrimSpace(t.Title)) > 0 && len(t.Title) <= 180 && len(t.Exercise) <= 140 &&
		slices.Contains([]string{"caffeine", "walking", "social", "bedtime", "training", "screens", "custom"}, t.Kind) &&
		slices.Contains([]string{"sleep", "energy", "focus", "morning focus", "steps", "work", "screen", "exercise", "protein", "load", "sleep quality"}, t.Metric) &&
		(t.Secondary == "" || slices.Contains([]string{"focus", "sleep", "steps", "exercise", "protein", "work", "energy", "morning focus", "screen"}, t.Secondary)) &&
		(t.Kind != "training" || strings.TrimSpace(t.Exercise) != "" && t.Target <= 300) &&
		t.Secondary != t.Metric && t.Days >= 3 && t.Days <= 42 && t.Target >= 0 && t.Target <= 100000 &&
		(t.Kind != "walking" || t.Target > 0) && (t.Kind != "bedtime" && t.Kind != "caffeine" || t.Target < 1440) &&
		(t.Baseline == 0 || t.Baseline == 7 || t.Baseline == 14)
}
func (t trial) baselineStart() string {
	if t.Baseline == 7 {
		return lifeShift(t.Start, -7)
	}
	return lifeShift(t.Start, -14)
}
func (t trial) dates(today string) []string {
	var days []string
	for d := t.Start; d <= today && len(days) < t.Days && (t.Pause == "" || d <= t.Pause) && (t.Stopped == "" || d <= t.Stopped); d = lifeShift(d, 1) {
		if !t.Excluded[d] {
			days = append(days, d)
		}
	}
	return days
}
func (t trial) complete(today string) bool {
	days := t.dates(today)
	return t.Stopped == "" && t.Pause == "" && len(days) == t.Days && days[len(days)-1] < today
}
func (b *trialShelf) change(cmd trialCommand, today string) error {
	if cmd.Op == "" || cmd.Op == "view" {
		return nil
	}
	if cmd.Op == "start" {
		for _, v := range b.Runs {
			if v.ID == cmd.ID {
				return nil
			}
			if v.Stopped == "" && !v.complete(today) {
				return bad("Finish or stop your current experiment first")
			}
		}
		if !cmd.Definition.valid() || len(cmd.ID) < 12 || len(cmd.ID) > 90 {
			return bad("Check your question, measures and duration")
		}
		t := trial{trialDefinition: cmd.Definition, ID: cmd.ID, Start: lifeShift(today, cmd.Definition.Baseline)}
		b.Runs = append([]trial{t}, b.Runs...)
		return nil
	}
	for i := range b.Runs {
		t := &b.Runs[i]
		if t.ID != cmd.ID {
			continue
		}
		switch cmd.Op {
		case "check":
			if cmd.Expected != nil && t.Logs[cmd.Date] != *cmd.Expected && t.Logs[cmd.Date] != cmd.Check {
				return problem{409, "Review this check-in. It changed on another device."}
			}
			if !slices.Contains([]string{"", "yes", "no", "unknown"}, cmd.Check.Met) || len(cmd.Check.Note) > 240 || cmd.Check.Energy < 0 || cmd.Check.Energy > 5 ||
				!(slices.Contains(t.dates(today), cmd.Date) || cmd.Date >= t.baselineStart() && cmd.Date < t.Start && cmd.Date <= today && lifeShift(cmd.Date, 0) == cmd.Date) {
				return bad("Choose an experiment day and a rating from 1 to 5")
			}
			if t.Logs == nil {
				t.Logs = map[string]trialCheck{}
			}
			t.Logs[cmd.Date] = cmd.Check
		case "pause":
			if t.Pause == "" && !t.complete(today) && t.Stopped == "" && today >= t.Start {
				t.Pause = today
			}
		case "resume":
			if t.Pause != "" && t.Stopped == "" {
				if t.Excluded == nil {
					t.Excluded = map[string]bool{}
				}
				for d := lifeShift(t.Pause, 1); d < today; d = lifeShift(d, 1) {
					t.Excluded[d] = true
				}
				t.Pause = ""
			}
		case "stop":
			if !t.complete(today) && t.Stopped == "" {
				t.Stopped = today
			}
		case "keep", "remove":
			if !t.complete(today) {
				return bad("Complete the experiment first")
			}
			if b.Goals == nil {
				b.Goals = map[string]trialDefinition{}
			}
			k := trialKey(t.trialDefinition)
			if cmd.Op == "keep" {
				b.Goals[k] = t.trialDefinition
			} else {
				delete(b.Goals, k)
			}
		default:
			return bad("Choose an experiment action")
		}
		return nil
	}
	return bad("Reopen your experiment history")
}

func addNightData(days map[string]map[string]float64, rows []healthRow, loc *time.Location, exercise string, reps ...int) {
	nights := map[string][]stepSlice{}
	for _, r := range rows {
		e := r.Entry
		at := e.At.In(loc)
		date := lifeKey(at)
		minute := at.Hour()*60 + at.Minute()
		if e.Type == "sleep" {
			if minute < 720 {
				date = lifeShift(date, -1)
				minute += 1440
			}
			if minute < 1080 || !e.End.After(e.At) {
				continue
			}
			if v := days[date]; v != nil {
				nights[date] = append(nights[date], stepSlice{e.At, e.End, 1.0 / 3600, 1, r.Changed})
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
		days[date]["sleep"] = resolveSteps(parts)
	}
}
func trialStatus(t trialDefinition, d map[string]float64) string {
	switch t.Kind {
	case "walking":
		if n, ok := d["steps"]; ok {
			if n >= float64(t.Target) {
				return "yes"
			}
			return "no"
		}
	case "bedtime":
		if n := d["bed"]; n > 0 {
			delta := math.Abs(math.Mod(n, 1440) - float64(t.Target))
			if min(delta, 1440-delta) <= 30 {
				return "yes"
			}
			return "no"
		}
	case "training":
		if n, ok := d["hour"]; ok {
			if n >= 12 {
				return "yes"
			}
			return "no"
		}
	case "caffeine":
		if n, ok := d["last caffeine"]; ok && n >= float64(t.Target) {
			return "no"
		}
	case "screens":
		if d["screen before bed"] > 0 {
			return "no"
		}
	case "social":
		if d["social morning"] > 0 {
			return "no"
		}
	}
	return "unknown"
}
func trialRows(t trial, days map[string]map[string]float64, today string) []trialDay {
	out := []trialDay{}
	row := func(k string, base bool) {
		d := days[k]
		check := t.Logs[k]
		status := trialStatus(t.trialDefinition, d)
		if check.Met != "" {
			status = check.Met
		}
		value := func(name string) *float64 {
			v, ok := d[name]
			if (name == "energy" || name == "sleep quality") && check.Energy > 0 {
				v = float64(check.Energy)
				ok = v > 0
			}
			if name == "morning focus" && (t.Kind == "bedtime" || t.Kind == "screens" || t.Kind == "caffeine") {
				v, ok = days[lifeShift(k, 1)][name]
			}
			if !ok {
				return nil
			}
			return &v
		}
		out = append(out, trialDay{k, status, base, value(t.Metric), value(t.Secondary), check})
	}
	for k := t.baselineStart(); k < t.Start && k <= today; k = lifeShift(k, 1) {
		row(k, true)
	}
	for _, k := range t.dates(today) {
		row(k, false)
	}
	return out
}

// Match each completed observation to the closest unused baseline day
// of the same weekday. Do not impute zeros for missing observations.
func trialComparison(rows []trialDay, today string, training, secondary bool) fields {
	before, after := []float64{}, []float64{}
	used := map[string]bool{}
	get := func(d trialDay) *float64 {
		if secondary {
			return d.Second
		}
		return d.Value
	}
	for _, r := range rows {
		if r.Before || r.Date >= today || get(r) == nil {
			continue
		}
		if training {
			if r.Status == "yes" {
				after = append(after, *get(r))
			} else if r.Status == "no" {
				before = append(before, *get(r))
			}
			continue
		}
		date, _ := time.Parse(time.DateOnly, r.Date)
		for i := len(rows) - 1; i >= 0; i-- {
			p := rows[i]
			day, _ := time.Parse(time.DateOnly, p.Date)
			if p.Before && !used[p.Date] && day.Weekday() == date.Weekday() && get(p) != nil {
				before = append(before, *get(p))
				after = append(after, *get(r))
				used[p.Date] = true
				break
			}
		}
	}
	result := fields{"before": before, "after": after}
	if min(len(before), len(after)) >= 3 {
		avg := func(values []float64) float64 {
			sum := 0.
			for _, n := range values {
				sum += n
			}
			return sum / float64(len(values))
		}
		delta := avg(after) - avg(before)
		var deviation float64
		if !training {
			for i := range after {
				deviation += math.Pow(after[i]-before[i]-delta, 2)
			}
			deviation = math.Sqrt(deviation / float64(len(after)-1))
			result["spread"] = deviation
		}
		result["delta"] = delta
	}
	return result
}

// A run belongs to its owning module. No source rows are copied into history.
// Each report is recalculated using the permissions and corrections of today.
func (s *server) trialData(a appRequest, t trial, end time.Time) (map[string]map[string]float64, error) {
	loc := end.Location()
	data := map[string]map[string]float64{}
	begin, err := time.ParseInLocation(time.DateOnly, t.baselineStart(), loc)
	if err != nil {
		return nil, err
	}
	dates := t.dates(lifeKey(end))
	if len(dates) > 0 && len(dates) == t.Days {
		last, _ := time.ParseInLocation(time.DateOnly, lifeShift(dates[len(dates)-1], 1), loc)
		if last.Before(end) {
			end = last
		}
	}
	count := 0
	for d := begin; !d.After(end); d = d.AddDate(0, 0, 1) {
		data[lifeKey(d)] = map[string]float64{}
		count++
	}
	if count < 1 || count > 366 {
		return nil, bad("Choose a shorter experiment period")
	}
	_, profile, e := getCoach(a)
	if e != nil {
		return nil, e
	}
	source := func(name string) (appRequest, bool, error) {
		if name == a.App {
			return a, true, nil
		}
		if profile["share"] != "yes" {
			return appRequest{}, false, nil
		}
		return s.wellbeingSource(a, name, true)
	}
	if h, ok, e := source("health"); e != nil {
		return nil, e
	} else if ok {
		raw, err := s.healthPeriod(h, healthInput{Day: lifeKey(end), Zone: loc.String(), Days: count})
		if err != nil {
			return nil, err
		}
		board := raw.(fields)
		for _, d := range board["days"].([]healthDay) {
			if target := data[d.Day]; target != nil {
				for _, k := range []string{"steps", "exercise", "protein", "water"} {
					if n, found := d.Values[k]; found {
						target[k] = n
					}
				}
			}
		}
		addNightData(data, board["entries"].([]healthRow), loc, t.Exercise, t.Target)
	}
	if d, ok, e := source("daily"); e != nil {
		return nil, e
	} else if ok {
		items, records, err := wellbeingCalendar(d, strings.Fields("usage work browser classification preferences reflection"), false)
		if err != nil {
			return nil, err
		}
		var focus focusState
		if m, ok, err := s.wellbeingSource(d, "mind", true); err != nil {
			return nil, err
		} else if ok {
			focus, err = wellbeingFocus(m)
			if err != nil {
				return nil, err
			}
			focus.eachTrackedSegment(time.Now().UnixMilli(), func(seg timeSegment) {
				if seg.Mode != "Focus" || seg.Break {
					return
				}
				start := time.UnixMilli(seg.Start).In(loc)
				if v := data[lifeKey(start)]; v != nil && start.Hour() < 12 {
					until := time.Date(start.Year(), start.Month(), start.Day(), 12, 0, 0, 0, loc)
					v["morning focus"] += float64(min(until.UnixMilli(), seg.End)-seg.Start) / 60000
				}
			})
		}
		r := dailyReport(time.Date(end.Year(), end.Month(), end.Day(), 0, 0, 0, 0, loc), count, records, nil, nil, focus, nil, items)
		for _, day := range r["days"].([]dailyDay) {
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
			if v := data[lifeKey(at)]; v != nil && r.Values["energy"] > 0 && at.Hour() < 12 {
				v["energy"] = r.Values["energy"]
			}
		}
		if t.Kind == "social" || t.Kind == "screens" {
			book, err := d.personalSnapshot("limit-book", "v1")
			if err != nil {
				return nil, err
			}
			var groups limitBook
			if book.Version != 0 && json.Unmarshal(book.Data, &groups) != nil {
				return nil, bad("Check group data")
			}
			social := map[string]bool{}
			for _, g := range groups.Groups {
				if strings.EqualFold(g.Name, "Social media") {
					social[g.ID] = true
				}
			}
			if len(groups.Groups) > 0 {
				for day := begin.UTC().AddDate(0, 0, -1); !day.After(end.AddDate(0, 0, 1)); day = day.AddDate(0, 0, 1) {
					x, err := d.personalSnapshot("limit-use", lifeKey(day))
					if err != nil {
						return nil, err
					}
					var intervals []limitInterval
					if x.Version == 0 || json.Unmarshal(x.Data, &intervals) != nil {
						continue
					}
					for _, i := range intervals {
						if i.Event != "" || i.End <= i.Start {
							continue
						}
						at := time.UnixMilli(i.Start).In(loc)
						if v := data[lifeKey(at)]; v != nil && social[i.Group] && at.Hour() < 12 {
							v["social morning"] = 1
						}
						for _, key := range []string{lifeKey(at), lifeShift(lifeKey(at), -1)} {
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

func (s *server) trialAPI(a appRequest, in lifeInput, now time.Time) (any, error) {
	cmd := *in.Trial
	today := lifeKey(now)
	row, err := a.personal("personal-experiments", "v1")
	if err != nil {
		return nil, err
	}
	var shelf trialShelf
	if row.Version > 0 {
		if err = json.Unmarshal(row.Data, &shelf); err != nil {
			return nil, err
		}
	}
	if cmd.Op == "preview" {
		if !cmd.Definition.valid() {
			return nil, bad("Check your question, exercise and measures")
		}
		t := trial{trialDefinition: cmd.Definition, Start: today}
		data, err := s.trialData(a, t, now)
		if err != nil {
			return nil, err
		}
		return fields{"rows": trialRows(t, data, today), "today": today}, nil
	}
	if err = shelf.change(cmd, today); err != nil {
		return nil, err
	}
	out := fields{"today": today}
	var history []fields
	var selected *trial
	finished := 0
	for i := range shelf.Runs {
		v := &shelf.Runs[i]
		status := "Running"
		switch {
		case v.Stopped != "":
			status = "Stopped"
		case v.complete(today):
			status = "Complete"
			finished++
		case v.Pause != "":
			status = "Paused"
		case v.Start > today:
			status = "Baseline"
		}
		history = append(history, fields{"id": v.ID, "title": v.Title, "start": v.Start, "status": status})
		if cmd.ID == v.ID || cmd.ID == "" && i == 0 {
			selected = v
			out["status"] = status
		}
	}
	out["runs"] = history
	out["finished"] = finished
	out["goals"] = shelf.Goals
	if cmd.Op == "view" && cmd.ID == "" && (len(history) == 0 || history[0]["status"] == "Complete" || history[0]["status"] == "Stopped") {
		sample, e := s.trialData(a, trial{Start: lifeShift(today, -14), trialDefinition: trialDefinition{Days: 15}}, now)
		if e != nil {
			return nil, e
		}
		out["pattern"] = trialPattern(sample, today)
	}
	if selected != nil {
		t := *selected
		data, err := s.trialData(a, t, now)
		if err != nil {
			return nil, err
		}
		observations := trialRows(t, data, today)
		out["trial"] = t.trialDefinition
		out["id"] = t.ID
		out["start"] = t.Start
		out["rows"] = observations
		out["comparison"] = trialComparison(observations, today, t.Kind == "training", false)
		if t.Secondary != "" {
			out["secondary"] = trialComparison(observations, today, t.Kind == "training", true)
		}
		_, out["kept"] = shelf.Goals[trialKey(t.trialDefinition)]
	}
	changed := false
	for i := range shelf.Runs {
		v := &shelf.Runs[i]
		if v.complete(today) && !v.Earned {
			item, log, e := lifeRead(a)
			if e != nil {
				return nil, e
			}
			score := log.Days[today]
			score.ExperimentXP += 100
			log.Days[today] = score
			if _, e = a.save(item, log); e != nil {
				return nil, e
			}
			v.Earned = true
			changed = true
		}
	}
	if changed || cmd.Op != "" && cmd.Op != "view" {
		if _, err = a.save(row, shelf); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// The overview reuses its existing measurements. Opening a report requests
// the longer date range and any authorized, related measurements on demand.
func trialCard(a appRequest, out fields, days []healthDay, today string) error {
	x, e := a.personalSnapshot("personal-experiments", "v1")
	if e != nil || x.Version == 0 {
		return e
	}
	var b trialShelf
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
	active := t.dates(today)
	n := 0
	index := lifeDayValues(days)
	for _, k := range active {
		status := trialStatus(t.trialDefinition, index[k])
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
	} else if t.complete(today) {
		label = "Review results"
	}
	out["run"] = fields{"title": t.Title, "status": label, "day": len(active), "days": t.Days, "met": n, "start": t.Start}
	return nil
}

// Match the latest 28 complete days without reusing a control. A missing
// meal is not evidence of avoiding caffeine, so only compare recorded nights.
func trialPattern(data map[string]map[string]float64, today string) fields {
	type observation struct {
		date  string
		yes   bool
		value float64
	}
	for _, walking := range []bool{false, true} {
		var sample []observation
		for i := 28; i > 0; i-- {
			day := lifeShift(today, -i)
			row := data[day]
			v, ok := row["last caffeine"]
			outcome, known := row["sleep"]
			group := v >= 960
			if walking {
				v, ok = row["steps"]
				outcome, known = row["energy"]
				group = v >= 8000
			}
			if ok && known {
				sample = append(sample, observation{day, group, outcome})
			}
		}
		used := map[string]bool{}
		total := 0.
		n := 0
		for _, p := range sample {
			if !p.yes {
				continue
			}
			d, _ := time.Parse(time.DateOnly, p.date)
			for _, q := range sample {
				e, _ := time.Parse(time.DateOnly, q.date)
				if q.yes || used[q.date] || d.Weekday() != e.Weekday() {
					continue
				}
				used[q.date] = true
				n++
				total += p.value - q.value
				break
			}
		}
		if n < 4 || math.Abs(total/float64(n)) < .15 {
			continue
		}
		kind, title, metric := "caffeine", "Does late caffeine affect your sleep?", "hours of sleep on late vs earlier caffeine days"
		if walking {
			kind, title, metric = "walking", "Are active days also higher-energy days?", "energy points on 8,000+ vs lower step days"
		}
		return fields{"kind": kind, "title": title, "detail": fmt.Sprintf("%s – %s · %d weekday pairs · %d days missing measurements. %+.1f %s. Other factors may be involved.", lifeShift(today, -28), lifeShift(today, -1), n, 28-len(sample), total/float64(n), metric)}
	}
	return nil
}
