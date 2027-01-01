package model

import (
	"fmt"
	"lifeos/backend/internal/platform"
	"math"
	"slices"
	"strings"
	"time"
)

type TrialDefinition struct {
	Title, Kind, Metric, Secondary, Exercise string
	Days, Baseline, Target                   int
}

type TrialCheck struct {
	Met    string
	Energy int
	Note   string
}

type Trial struct {
	TrialDefinition
	ID, Start, Pause, Stopped string
	Excluded                  map[string]bool
	Logs                      map[string]TrialCheck
	Earned                    bool
}

type TrialShelf struct {
	Runs  []Trial
	Goals map[string]TrialDefinition
}

type TrialCommand struct {
	Op, ID, Date string
	Definition   TrialDefinition
	Check        TrialCheck
	Expected     *TrialCheck
}

type TrialDay struct {
	Date, Status  string
	Before        bool
	Value, Second *float64
	Check         TrialCheck
}

func TrialKey(t TrialDefinition) string {
	if t.Kind == "custom" {
		return t.Title
	}
	return t.Kind
}

func (t TrialDefinition) Valid() bool {
	return len(strings.TrimSpace(t.Title)) > 0 && len(t.Title) <= 180 && len(t.Exercise) <= 140 &&
		slices.Contains([]string{"caffeine", "walking", "social", "bedtime", "training", "screens", "custom"}, t.Kind) &&
		slices.Contains([]string{"sleep", "energy", "focus", "morning focus", "steps", "work", "screen", "exercise", "protein", "load", "sleep quality"}, t.Metric) &&
		(t.Secondary == "" || slices.Contains([]string{"focus", "sleep", "steps", "exercise", "protein", "work", "energy", "morning focus", "screen"}, t.Secondary)) &&
		(t.Kind != "training" || strings.TrimSpace(t.Exercise) != "" && t.Target <= 300) &&
		t.Secondary != t.Metric && t.Days >= 3 && t.Days <= 42 && t.Target >= 0 && t.Target <= 100000 &&
		(t.Kind != "walking" || t.Target > 0) && (t.Kind != "bedtime" && t.Kind != "caffeine" || t.Target < 1440) &&
		(t.Baseline == 0 || t.Baseline == 7 || t.Baseline == 14)
}

func (t Trial) BaselineStart() string {
	if t.Baseline == 7 {
		return LifeShift(t.Start, -7)
	}
	return LifeShift(t.Start, -14)
}

func (t Trial) Dates(today string) []string {
	var days []string
	for d := t.Start; d <= today && len(days) < t.Days && (t.Pause == "" || d <= t.Pause) && (t.Stopped == "" || d <= t.Stopped); d = LifeShift(d, 1) {
		if !t.Excluded[d] {
			days = append(days, d)
		}
	}
	return days
}

func (t Trial) Complete(today string) bool {
	days := t.Dates(today)
	return t.Stopped == "" && t.Pause == "" && len(days) == t.Days && days[len(days)-1] < today
}

func (b *TrialShelf) Change(cmd TrialCommand, today string) error {
	if cmd.Op == "" || cmd.Op == "view" {
		return nil
	}
	if cmd.Op == "start" {
		for _, v := range b.Runs {
			if v.ID == cmd.ID {
				return nil
			}
			if v.Stopped == "" && !v.Complete(today) {
				return platform.Bad("Finish or stop your current experiment first")
			}
		}
		if !cmd.Definition.Valid() || len(cmd.ID) < 12 || len(cmd.ID) > 90 {
			return platform.Bad("Check your question, measures and duration")
		}
		t := Trial{TrialDefinition: cmd.Definition, ID: cmd.ID, Start: LifeShift(today, cmd.Definition.Baseline)}
		b.Runs = append([]Trial{t}, b.Runs...)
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
				return platform.Problem{Code: 409, Text: "Review this check-in. It changed on another device."}
			}
			if !slices.Contains([]string{"", "yes", "no", "unknown"}, cmd.Check.Met) || len(cmd.Check.Note) > 240 || cmd.Check.Energy < 0 || cmd.Check.Energy > 5 ||
				!(slices.Contains(t.Dates(today), cmd.Date) || cmd.Date >= t.BaselineStart() && cmd.Date < t.Start && cmd.Date <= today && LifeShift(cmd.Date, 0) == cmd.Date) {
				return platform.Bad("Choose an experiment day and a rating from 1 to 5")
			}
			if t.Logs == nil {
				t.Logs = map[string]TrialCheck{}
			}
			t.Logs[cmd.Date] = cmd.Check
		case "pause":
			if t.Pause == "" && !t.Complete(today) && t.Stopped == "" && today >= t.Start {
				t.Pause = today
			}
		case "resume":
			if t.Pause != "" && t.Stopped == "" {
				if t.Excluded == nil {
					t.Excluded = map[string]bool{}
				}
				for d := LifeShift(t.Pause, 1); d < today; d = LifeShift(d, 1) {
					t.Excluded[d] = true
				}
				t.Pause = ""
			}
		case "stop":
			if !t.Complete(today) && t.Stopped == "" {
				t.Stopped = today
			}
		case "keep", "remove":
			if !t.Complete(today) {
				return platform.Bad("Complete the experiment first")
			}
			if b.Goals == nil {
				b.Goals = map[string]TrialDefinition{}
			}
			k := TrialKey(t.TrialDefinition)
			if cmd.Op == "keep" {
				b.Goals[k] = t.TrialDefinition
			} else {
				delete(b.Goals, k)
			}
		default:
			return platform.Bad("Choose an experiment action")
		}
		return nil
	}
	return platform.Bad("Reopen your experiment history")
}

func TrialStatus(t TrialDefinition, d map[string]float64) string {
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

func TrialRows(t Trial, days map[string]map[string]float64, today string) []TrialDay {
	out := []TrialDay{}
	row := func(k string, base bool) {
		d := days[k]
		check := t.Logs[k]
		status := TrialStatus(t.TrialDefinition, d)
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
				v, ok = days[LifeShift(k, 1)][name]
			}
			if !ok {
				return nil
			}
			return &v
		}
		out = append(out, TrialDay{k, status, base, value(t.Metric), value(t.Secondary), check})
	}
	for k := t.BaselineStart(); k < t.Start && k <= today; k = LifeShift(k, 1) {
		row(k, true)
	}
	for _, k := range t.Dates(today) {
		row(k, false)
	}
	return out
}

// Match each completed observation to the closest unused baseline day
// of the same weekday. Do not impute zeros for missing observations.
func TrialComparison(rows []TrialDay, today string, training, secondary bool) platform.Fields {
	before, after := []float64{}, []float64{}
	used := map[string]bool{}
	get := func(d TrialDay) *float64 {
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
	result := platform.Fields{"before": before, "after": after}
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

// Match the latest 28 complete days without reusing a control. A missing
// meal is not evidence of avoiding caffeine, so only compare recorded nights.
func TrialPattern(data map[string]map[string]float64, today string) platform.Fields {
	type observation struct {
		date  string
		yes   bool
		value float64
	}
	for _, walking := range []bool{false, true} {
		var sample []observation
		for i := 28; i > 0; i-- {
			day := LifeShift(today, -i)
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
		return platform.Fields{"kind": kind, "title": title, "detail": fmt.Sprintf("%s – %s · %d weekday pairs · %d days missing measurements. %+.1f %s. Other factors may be involved.", LifeShift(today, -28), LifeShift(today, -1), n, 28-len(sample), total/float64(n), metric)}
	}
	return nil
}
