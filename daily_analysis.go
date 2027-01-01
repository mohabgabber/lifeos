package main

import (
	"fmt"
	"math"
	"slices"
	"sort"
	"strings"
	"time"
)

type dailySpan struct {
	Start    int64  `json:"start"`
	End      int64  `json:"end"`
	Label    string `json:"label"`
	Category string `json:"category"`
	Source   string `json:"source"`
	Planned  bool   `json:"planned"`
}
type dailyDay struct {
	Day        string             `json:"day"`
	Values     map[string]float64 `json:"values"`
	Sources    map[string]string  `json:"sources"`
	Categories map[string]float64 `json:"categories"`
}

func dailyMinutes(spans []dailySpan, lo, hi int64) float64 {
	sort.Slice(spans, func(i, j int) bool { return spans[i].Start < spans[j].Start })
	n := int64(0)
	for _, s := range spans {
		from, to := max(lo, s.Start), min(hi, s.End)
		if to > from {
			n += to - from
			lo = to
		}
	}
	return float64(n) / 60000
}
func dailyOccurs(v dailyRecord, day time.Time) (int64, int64, bool) {
	return dailyBetween(v, day, day.AddDate(0, 0, 1))
}

// Use an exclusive end so a meeting ending at the start of a focus window
// or starting exactly when it finishes leaves the window free.
func dailyBetween(v dailyRecord, day, until time.Time) (int64, int64, bool) {
	if v.Start == 0 {
		return 0, 0, false
	}
	lo, hi := day.UnixMilli(), until.UnixMilli()
	if v.Repeat == "" || v.Repeat == "none" {
		return v.Start, v.End, v.Start < hi && max(v.End, v.Start+1) > lo
	}
	zone, err := time.LoadLocation(v.Zone)
	if err != nil {
		return 0, 0, false
	}
	base := time.UnixMilli(v.Start).In(zone)
	// Recurrences are local wall times. A day can be 23 or 25 hours.
	lookback := 1 + int((v.End-v.Start)/86400000)
	local := day.In(zone)
	noon := time.Date(local.Year(), local.Month(), local.Day(), 12, 0, 0, 0, zone)
	for i := -min(lookback, 368); i <= 2; i++ {
		date := noon.AddDate(0, 0, i)
		start := time.Date(date.Year(), date.Month(), date.Day(), base.Hour(), base.Minute(), base.Second(), 0, zone)
		if start.Before(base.Truncate(time.Second)) || start.UnixMilli() >= hi {
			continue
		}
		weekend := start.Weekday() == time.Saturday || start.Weekday() == time.Sunday
		if v.Options["weekend"] == "fri-sat" {
			weekend = start.Weekday() == time.Friday || start.Weekday() == time.Saturday
		}
		switch v.Repeat {
		case "weekdays":
			if weekend {
				continue
			}
		case "weekends":
			if !weekend {
				continue
			}
		case "weekly":
			if start.Weekday() != base.Weekday() {
				continue
			}
		case "monthly":
			if start.Day() != base.Day() {
				continue
			}
		case "yearly":
			if start.Month() != base.Month() || start.Day() != base.Day() {
				continue
			}
		}
		at := start.UnixMilli()
		end := at + v.End - v.Start
		if max(end, at+1) > lo {
			return at, end, true
		}
	}
	return 0, 0, false
}
func dailySleepRank(source string) int {
	switch {
	case strings.HasPrefix(source, "manual") || strings.HasPrefix(source, "Corrected"):
		return 4
	case strings.HasPrefix(source, "Health Connect"):
		return 3
	case strings.HasPrefix(source, "Sleep API"):
		return 2
	default:
		return 1
	}
}

// Resolve only overlapping detections. An unrelated manual nap must not
// suppress the entire overnight reading from a wearable.
func dailySleep(spans []dailySpan) []dailySpan {
	sort.SliceStable(spans, func(i, j int) bool { return dailySleepRank(spans[i].Source) > dailySleepRank(spans[j].Source) })
	kept := []dailySpan{}
	for _, s := range spans {
		if !slices.ContainsFunc(kept, func(k dailySpan) bool {
			return k.End > s.Start && s.End > k.Start && dailySleepRank(k.Source) > dailySleepRank(s.Source)
		}) {
			kept = append(kept, s)
		}
	}
	return kept
}
func dailyReport(date time.Time, count int, records []dailyRecord, entries []healthRow, targets map[string]float64, state focusState, mind []mindRecord, items []appItem) fields {
	totals := healthDays(entries, date, count)
	days := []dailyDay{}
	timeline := []dailySpan{}
	observed := []dailySpan{}
	for _, x := range entries {
		v := x.Entry
		if v.Type == "sleep" || v.Type == "workout" {
			cat := "Exercise"
			if v.Type == "sleep" {
				cat = "Sleep"
			}
			observed = append(observed, dailySpan{v.At.UnixMilli(), v.End.UnixMilli(), v.Name, cat, v.Source, false})
		}
	}
	state.eachTrackedSegment(time.Now().UnixMilli(), func(v timeSegment) {
		if v.Mode == "Focus" && !v.Break {
			observed = append(observed, dailySpan{v.Start, v.End, "Focus", "Focus", "Focus timer", false})
		}
		if v.Activity != "" {
			category := v.Activity
			if category == "Focus" {
				category = "Custom · Focus"
			}
			observed = append(observed, dailySpan{v.Start, v.End, category, v.Activity, "Activity clock", false})
		}
	})
	for _, m := range mind {
		if m.Kind == "Meditation" {
			observed = append(observed, dailySpan{m.At - int64(m.Minutes)*60000, m.At, m.Name, "Meditation", "Mind", false})
		}
	}
	plans := []dailyRecord{}
	apps := dailyAppSettings(items, records)
	records = combineDeviceUsage(records, date.Location())
	digital := map[string]map[string]float64{}
	places := map[string][]fields{}
	var namedVisits []dailySpan
	for _, r := range records {
		if r.Kind != "usage" && r.Kind != "browser" {
			continue
		}
		key := time.UnixMilli(r.Start).In(date.Location()).Format(time.DateOnly)
		if key < date.AddDate(0, 0, 1-count).Format(time.DateOnly) || key > date.Format(time.DateOnly) {
			continue
		}
		if digital[key] == nil {
			digital[key] = map[string]float64{}
		}
		for k, v := range r.Values {
			if !strings.HasPrefix(k, "slot:") && (r.Kind == "browser") == strings.HasPrefix(k, "site:") {
				digital[key][k] += v
			}
		}
	}
	window := (count - 1) / 2
	prefs := dailyRecord{}
	for _, v := range records {
		if v.Kind == "preferences" {
			prefs = v
		}
	}
	for _, v := range records {
		cat := v.Category
		switch v.Kind {
		case "task", "event", "appointment", "shift", "block", "medication", "plan", "routine":
			plans = append(plans, v)
			continue
		case "place":
			namedVisits = append(namedVisits, dailySpan{v.Start, v.End, v.Title, "Named visits", v.Source, false})
			continue
		case "sleep":
			cat = "Sleep"
		case "work":
			cat = "Work"
		case "activity":
			if cat == "" {
				cat = "Exercise"
			}
		case "meditation":
			cat = "Meditation"
		case "timeline":
			if c := apps[v.Title]; c != nil && c.Category != "" && v.Options["corrected"] != "yes" {
				cat = c.Category
			}
		default:
			continue
		}
		if cat == "" {
			cat = "Unclassified"
		}
		source := v.Source
		if v.Options["corrected"] == "yes" {
			source = "Corrected · " + source
		}
		if v.Confidence != "" {
			source += " · " + v.Confidence
		}
		observed = append(observed, dailySpan{v.Start, v.End, v.Title, cat, source, false})
	}
	for i, t := range totals {
		d := date.AddDate(0, 0, i-count+1)
		lo, hi := d.UnixMilli(), d.AddDate(0, 0, 1).UnixMilli()
		values := t.Values
		sources := map[string]string{}
		cats := map[string]float64{}
		byCat := map[string][]dailySpan{}
		planned := []dailySpan{}
		actual := []dailySpan{}
		for _, span := range observed {
			if span.End <= lo || span.Start >= hi {
				continue
			}
			byCat[span.Category] = append(byCat[span.Category], span)
		}
		if xs := byCat["Sleep"]; len(xs) > 0 {
			chosen := dailySleep(xs)
			byCat["Sleep"] = chosen
			list := []string{}
			for _, s := range chosen {
				if !slices.Contains(list, s.Source) {
					list = append(list, s.Source)
				}
			}
			sources["sleep"] = strings.Join(list, ", ")
		}
		// Visits are context, not a separate activity. Never add them to
		// time tracked or include private coordinates in the report.
		var visits []dailySpan
		for _, span := range namedVisits {
			if span.End > lo && span.Start < hi {
				visits = append(visits, span)
			}
		}
		if len(visits) > 0 {
			values["named places"] = dailyMinutes(visits, lo, hi)
			sources["named places"] = "Shared from this member’s Daily app"
			for _, v := range visits {
				from, to := max(lo, v.Start), min(hi, v.End)
				places[t.Day] = append(places[t.Day], fields{"name": v.Label, "start": from, "end": to, "focus": math.Round(dailyMinutes(byCat["Focus"], from, to)), "exercise": math.Round(dailyMinutes(byCat["Exercise"], from, to)), "work": math.Round(dailyMinutes(byCat["Work"], from, to))})
			}
		}
		for cat, spans := range byCat {
			n := dailyMinutes(spans, lo, hi)
			cats[cat] = n
			switch cat {
			case "Sleep":
				values["sleep"] = n / 60
			case "Work":
				values["work"] = n
			case "Focus":
				values["focus"] = n
			case "Meditation":
				values["meditation"] = n
			case "Exercise":
				values["exercise"] = n
			}
			actual = append(actual, spans...)
		}
		if len(actual) > 0 {
			values["tracked"] = dailyMinutes(actual, lo, hi)
		}
		for _, v := range plans {
			start, end, ok := dailyOccurs(v, d)
			if !ok {
				continue
			}
			cat := v.Category
			if v.Kind == "shift" {
				cat = "Work"
			}
			p := dailySpan{start, end, v.Title, cat, v.Source, true}
			if cat == "Work" {
				planned = append(planned, p)
			}
			if i == count-1 {
				timeline = append(timeline, p)
			}
		}
		if len(planned) > 0 {
			values["planned"] = dailyMinutes(planned, lo, hi)
			if n, ok := values["work"]; ok {
				values["overtime"] = math.Max(0, n-values["planned"])
			}
		}
		if i == count-1 {
			timeline = append(timeline, actual...)
		}
		var moods, stresses, energies []float64
		var phone dailyRecord
		for _, m := range mind {
			if m.Kind == "Mood" && m.At >= lo && m.At < hi {
				moods = append(moods, float64(m.Mood))
				stresses = append(stresses, float64(m.Stress))
			}
		}
		// Prefer the most recent aggregate from a source. Never sum a phone and a wearable.
		latest := map[string]int64{}
		for _, r := range records {
			if r.Start < lo || r.Start >= hi {
				continue
			}
			switch r.Kind {
			case "usage":
				if _, ok := values["screen"]; !ok || values["screen"] < r.Value {
					values["screen"] = r.Value
					sources["screen"] = r.Source
					phone = r
				}
			case "completion":
				values["completed"]++
			case "reflection":
				if n := r.Values["stress"]; n > 0 {
					stresses = append(stresses, n)
				}
				if n := r.Values["energy"]; n > 0 {
					energies = append(energies, n)
				}
				if n := r.Values["mood"]; n > 0 {
					moods = append(moods, n)
				}
			case "coffee":
				values["coffee"]++
				if r.Value > 0 {
					values["caffeine"] += r.Value
				}
			case "activity":
				if km := r.Values["km"]; km > 0 && (r.Title == "Walking" || r.Title == "Running") {
					values[r.Title+" km"] += km
				}
			case "measurement":
				if r.Start < latest[r.Category] {
					continue
				}
				if _, exists := values[r.Category]; exists && latest[r.Category] == 0 && r.Source != "manual" {
					continue
				}
				latest[r.Category] = r.Start
				values[r.Category] = r.Value
				sources[r.Category] = r.Source
			}
		}
		if phone.Kind == "usage" {
			apps.observe(phone, count-i-1, window, values)
			for k, n := range phone.Values {
				if slices.Contains([]string{"night", "longest", "activations", "unlocks", "launches", "switches", "workScreen", "meetingScreen", "pcScreen", "phoneScreen", "overlap"}, k) {
					values[k] = n
				}
			}
		}
		for key, series := range map[string][]float64{"mood": moods, "energy": energies, "stress": stresses} {
			if len(series) > 0 {
				values[key] = dailyMean(series)
			}
		}
		for k, v := range values {
			values[k] = math.Round(v*100) / 100
		}
		days = append(days, dailyDay{t.Day, values, sources, cats})
	}
	sort.SliceStable(timeline, func(i, j int) bool { return timeline[i].Start < timeline[j].Start })
	return fields{"digital": digital, "places": places, "brief": dailyBrief(days, prefs), "readings": dailyReadings(date, count, records), "days": days, "timeline": timeline, "suggestions": dailyAdvice(days, targets, prefs), "appTime": apps.report(date, count, prefs)}
}

// Compare completed days only. An absent measurement is never a zero.
func dailyBrief(days []dailyDay, prefs dailyRecord) []fields {
	brief := []fields{}
	if len(days) < 4 || prefs.Options["mode"] == "Passive" || !prefs.permits("goalReview") {
		return brief
	}
	for _, k := range []string{"focus", "screen", "steps", "sleep", "exercise", "unlocks"} {
		if slices.Contains(prefs.Steps, k) || prefs.Options["dismiss/"+k] == days[len(days)-1].Day {
			continue
		}
		var values []float64
		for _, d := range days[max(0, len(days)-9) : len(days)-1] {
			if n, ok := d.Values[k]; ok {
				values = append(values, n)
			}
		}
		if len(values) < 3 {
			continue
		}
		yesterday, ok := days[len(days)-2].Values[k]
		if !ok {
			continue
		}
		avg := dailyMean(values[:len(values)-1])
		if avg <= 0 || math.Abs(yesterday-avg) < avg*.12 {
			continue
		}
		name, unit, action, tab := k, " min", "Review your day", "Insights"
		switch k {
		case "focus":
			action = "Plan a focus block"
			tab = "Mind"
		case "screen":
			action = "Review app time"
		case "steps":
			unit = ""
			action = "Review movement"
			tab = "Body"
		case "sleep":
			unit = " h"
			action = "Compare sleep"
			tab = "Body"
		case "exercise":
			action = "Review workouts"
			tab = "Body"
		case "unlocks":
			unit = ""
			action = "Review distractions"
		}
		trend := "below"
		if yesterday > avg {
			trend = "above"
		}
		advice := ""
		switch {
		case k == "focus" && yesterday < avg:
			advice = "Try a shorter block today, starting with one task."
		case k == "focus":
			advice = "Save yesterday’s most productive time for another block."
		case k == "screen" && yesterday > avg:
			advice = "Check which app took the most time before planning your next break."
		case k == "steps" && yesterday < avg:
			advice = "Consider fitting a short walk into a break."
		case k == "sleep" && yesterday < avg:
			advice = "Compare your bedtime and wake time with your usual schedule."
		case k == "unlocks" && yesterday > avg:
			advice = "Try a focus block with your phone out of reach."
		default:
			advice = "Compare this with your weekly pattern."
		}
		brief = append(brief, fields{"title": fmt.Sprintf("Yesterday · %s %.0f%% %s usual", name, 100*math.Abs(yesterday-avg)/avg, trend),
			"evidence": fmt.Sprintf("%.1f%s compared with %.1f%s over the previous %d recorded days.", yesterday, unit, avg, unit, len(values)-1) + " " + advice, "action": action, "tab": tab})
		if len(brief) == 2 {
			break
		}
	}
	return brief
}
func dailyReadings(date time.Time, count int, records []dailyRecord) []fields {
	latest := map[string]dailyRecord{}
	from, until := date.AddDate(0, 0, 1-count).UnixMilli(), date.AddDate(0, 0, 1).UnixMilli()
	for _, v := range records {
		if v.Source == "" || v.Source == "manual" || v.Start < from || v.Start >= until {
			continue
		}
		key := v.Kind
		switch key {
		case "measurement":
			key = v.Category
		case "usage", "sleep", "activity":
		default:
			continue
		}
		if v.Start > latest[key].Start {
			latest[key] = v
		}
	}
	result := []fields{}
	for _, pair := range [][2]string{{"sleep", "Sleep"}, {"steps", "Steps"}, {"distance", "Distance"}, {"active kcal", "Active energy"}, {"floors", "Floors"}, {"activity", "Activity"}, {"usage", "Screen time"}, {"heart", "Heart rate"}, {"resting heart", "Resting heart rate"}, {"HRV", "HRV"}, {"breathing", "Breathing rate"}, {"oxygen", "Oxygen"}, {"weight", "Weight"}, {"height", "Height"}, {"lean mass", "Lean mass"}, {"body fat", "Body fat"}} {
		v := latest[pair[0]]
		value := strings.TrimSpace(fmt.Sprintf("%.2f", v.Value))
		value = strings.TrimRight(strings.TrimRight(value, "0"), ".")
		if v.Unit != "" {
			value += " " + v.Unit
		}
		switch v.Kind {
		case "sleep", "activity":
			value = fmt.Sprintf("%d min", (v.End-v.Start)/60000)
		case "usage":
			value = fmt.Sprintf("%.0f min", v.Value)
		}
		source := v.Source
		if source == "" {
			source = "No device sample in this period"
		} else if v.Confidence != "" {
			source += " · " + v.Confidence
		}
		result = append(result, fields{"name": pair[1], "value": value, "at": v.Start, "source": source})
	}
	return result
}
func dailyMean(v []float64) float64 {
	var sum float64
	for _, x := range v {
		sum += x
	}
	if len(v) == 0 {
		return 0
	}
	return sum / float64(len(v))
}
func dailyAdvice(days []dailyDay, targets map[string]float64, prefs dailyRecord) []fields {
	out := []fields{}
	if prefs.Options["mode"] == "Passive" || len(days) < 8 {
		return out
	}
	complete := days[:len(days)-1]
	add := func(code string, n int, avg, goal float64, series []dailyDay) {
		switchKey := "goalReview"
		if strings.Contains(code, "/") {
			switchKey = "linksReview"
		}
		if !prefs.permits(switchKey) {
			return
		}
		if slices.Contains(prefs.Steps, code) || prefs.Options["dismiss/"+code] == days[len(days)-1].Day {
			return
		}
		out = append(out, fields{"code": code, "count": n, "mean": math.Round(100*avg) / 100, "goal": goal, "from": series[0].Day, "to": series[len(series)-1].Day})
	}
	week := complete[max(0, len(complete)-7):]
	for _, metric := range []string{"sleep", "screen", "water", "work"} {
		goal := targets[metric]
		if v := prefs.Values[metric]; v > 0 {
			goal = v
		}
		if goal <= 0 {
			continue
		}
		var xs []float64
		miss := 0
		for _, d := range week {
			if n, ok := d.Values[metric]; ok {
				xs = append(xs, n)
				if (metric == "screen" || metric == "work") && n > goal || (metric == "sleep" || metric == "water") && n < goal {
					miss++
				}
			}
		}
		if len(xs) >= 5 && miss >= 4 {
			add(metric, len(xs), dailyMean(xs), goal, week)
		}
	}
	if !prefs.permits("linksReview") {
		return out
	}
	firstLink := len(out)
	for _, pair := range []dailyLink{
		{"sleep", "focus", "Sleep", "h", "focus", "min", "Plan a short focus block after breakfast", false},
		{"sleep", "mood", "Sleep", "h", "mood", "/5", "Leave five quiet minutes after waking before checking messages", false},
		{"exercise", "energy", "Exercise", "min", "energy", "/5", "Take a short walk after lunch if you feel up to it", false},
		{"screen", "sleep", "Screen time", "min", "sleep", "h", "Try one screen-free wind-down", false},
		{"meditation", "mood", "Meditation", "min", "mood", "/5", "Try a short breathing practice before your check-in", false},
		{"work", "focus", "Work", "min", "focus", "min", "Reserve an uninterrupted work block", false},
		{"steps", "energy", "Steps", "", "energy", "/5", "Take your next short call on foot if comfortable", false},
		{"switches", "focus", "App switches", "", "focus", "min", "Try one task with messages muted", false},
		{"longest", "stress", "Longest screen session", "min", "stress", "/5", "Plan a screen break and check in afterwards", false},
		{"overtime", "mood", "Time beyond planned work", "min", "mood", "/5", "Set a reminder to wrap up work", false},
		{"launches", "stress", "App opens", "", "stress", "/5", "Choose a fixed time to check messages", false},
		{"screen", "energy", "Screen time", "min", "next-day energy", "/5", "Put your phone away during dinner", true},
		{"distance", "energy", "Distance", "km", "energy", "/5", "Try a five-minute walk on a familiar route at a comfortable pace", false},
		{"HRV", "sleep", "Heart rate variability", "ms", "next-day sleep", "h", "Keep your bedtime steady on your next worknight", true},
		{"resting heart", "energy", "Resting pulse", "bpm", "energy", "/5", "Make space for a quiet break after lunch", false},
		{"breathing", "stress", "Breathing rate", "breaths/min", "stress", "/5", "Step away from notifications for five minutes after your next meeting", false},
		{"night", "sleep", "Late screen use", "min", "next-day sleep", "h", "Try a shorter evening screen window for a week", true},
		{"named places", "focus", "Recorded visits", "min", "focus", "min", "Pick a quiet spot for your next 15 minutes of focused work", false},
		{"workScreen", "stress", "Screens at work", "min", "stress", "/5", "Try a brief screen-free break between meetings", false},
		{"focus", "energy", "Focus time", "min", "next-day energy", "/5", "Try a 20-minute focus block followed by a five-minute break", true},
		{"sleep", "HRV", "Sleep", "h", "HRV", "ms", "Leave the last half hour before sleep free of screens", false},
		{"coffee", "sleep", "Coffee entries", "", "next-day sleep", "h", "Try moving your last coffee earlier in the day", true},
		{"work", "stress", "Work", "min", "next-day stress", "/5", "Reserve a break after your shift", true},
	} {
		link, ok := pair.summary(complete)
		if !ok {
			continue
		}
		code := pair.x + "/" + pair.y
		if pair.next {
			code += "Next"
		}
		if slices.Contains(prefs.Steps, code) || prefs.Options["dismiss/"+code] == days[len(days)-1].Day {
			continue
		}
		link["code"] = code
		out = append(out, link)
	}
	// Keep the report compact. Dismissing one pattern can reveal another.
	links := out[firstLink:]
	sort.SliceStable(links, func(i, j int) bool {
		return math.Abs(links[i]["mean"].(float64)) > math.Abs(links[j]["mean"].(float64))
	})
	return out[:min(len(out), firstLink+3)]
}

type dailyLink struct {
	x, y, labelX, unitX, labelY, unitY, experiment string
	next                                           bool
}

// Pair actual dates before comparing. Incomplete days and missing values
// stay unknown. Require meaningful support on both sides of the split.
func (link dailyLink) summary(days []dailyDay) (fields, bool) {
	var x, y []float64
	first, last := "", ""
	for i, d := range days {
		j := i
		if link.next {
			j++
			if j >= len(days) {
				break
			}
			date, e := time.Parse(time.DateOnly, d.Day)
			if e != nil || date.AddDate(0, 0, 1).Format(time.DateOnly) != days[j].Day {
				continue
			}
		}
		a, ok := d.Values[link.x]
		b, both := days[j].Values[link.y]
		if !ok || !both {
			continue
		}
		if first == "" {
			first = d.Day
		}
		last = days[j].Day
		x = append(x, a)
		y = append(y, b)
	}
	if len(x) < 14 {
		return nil, false
	}
	mx, my := dailyMean(x), dailyMean(y)
	var xx, xy, yy float64
	var low, high []float64
	for i, v := range x {
		dx, dy := v-mx, y[i]-my
		xy += dx * dy
		xx += dx * dx
		yy += dy * dy
		if v >= mx {
			high = append(high, y[i])
		} else {
			low = append(low, y[i])
		}
	}
	if xx <= 0 || yy <= 0 || min(len(low), len(high)) < 4 {
		return nil, false
	}
	r := xy / math.Sqrt(xx*yy)
	// A family of approximately 24 exploratory pairs is screened. Require
	// stronger support with short histories to limit coincidental matches.
	if math.Abs(r) < math.Max(.45, math.Tanh(3.1/math.Sqrt(float64(len(x)-3)))) {
		return nil, false
	}
	// A single outlier must not reverse the direction shown in the card.
	hi, lo := dailyMean(high), dailyMean(low)
	if (hi-lo)*r <= 0 || math.Round(hi*10) == math.Round(lo*10) {
		return nil, false
	}
	label := func(n float64, u string) string {
		return strings.TrimSpace(fmt.Sprintf("%.1f %s", n, u))
	}
	// Suppress reversals after separating days off from working days.
	var strata [2][]int
	for i, d := range days {
		j := i
		if link.next {
			j++
		}
		if j >= len(days) {
			continue
		}
		when, e := time.Parse(time.DateOnly, d.Day)
		if e != nil {
			continue
		}
		if _, ok := d.Values[link.x]; !ok {
			continue
		}
		if _, ok := days[j].Values[link.y]; !ok {
			continue
		}
		group := 0
		if when.Weekday() == time.Saturday || when.Weekday() == time.Sunday {
			group = 1
		}
		strata[group] = append(strata[group], i)
	}
	for _, pool := range strata {
		var below, above []float64
		for _, i := range pool {
			j := i
			if link.next {
				j++
			}
			if days[i].Values[link.x] >= mx {
				above = append(above, days[j].Values[link.y])
			} else {
				below = append(below, days[j].Values[link.y])
			}
		}
		if min(len(below), len(above)) >= 4 && (observedMedian(above)-observedMedian(below))*r < 0 {
			return nil, false
		}
	}
	return fields{
		"count": len(x), "mean": math.Round(r*100) / 100, "goal": 0, "from": first, "to": last,
		"title": link.labelX + " and " + link.labelY, "experiment": link.experiment,
		"evidence": fmt.Sprintf("When %s reached %s or more, %s averaged %s across %d days. Below that, it averaged %s across %d days. This association can reflect other factors.", strings.ToLower(link.labelX), label(mx, link.unitX), link.labelY, label(hi, link.unitY), len(high), label(lo, link.unitY), len(low)),
	}, true
}
