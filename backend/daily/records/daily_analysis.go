package records

import (
	"fmt"
	dailymodel "lifeos/backend/daily/model"
	healthmodel "lifeos/backend/health/model"
	"lifeos/backend/internal/platform"
	"math"
	"slices"
	"sort"
	"strings"
	"time"
)

func DailyOccurs(v DailyRecord, day time.Time) (int64, int64, bool) {
	return DailyBetween(v, day, day.AddDate(0, 0, 1))
}

// Use an exclusive end so a meeting ending at the start of a focus window
// or starting exactly when it finishes leaves the window free.
func DailyBetween(v DailyRecord, day, until time.Time) (int64, int64, bool) {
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

func DailyReport(date time.Time, count int, records []DailyRecord, entries []healthmodel.HealthRow, targets map[string]float64, state dailymodel.FocusState, mind []dailymodel.MindRecord, items []platform.AppItem) platform.Fields {
	totals := healthmodel.HealthDays(entries, date, count)
	days := []dailymodel.DailyDay{}
	timeline := []dailymodel.DailySpan{}
	observed := []dailymodel.DailySpan{}
	for _, x := range entries {
		v := x.Entry
		if v.Type == "sleep" || v.Type == "workout" {
			cat := "Exercise"
			if v.Type == "sleep" {
				cat = "Sleep"
			}
			observed = append(observed, dailymodel.DailySpan{Start: v.At.UnixMilli(), End: v.End.UnixMilli(), Label: v.Name, Category: cat, Source: v.Source, Planned: false})
		}
	}
	state.EachTrackedSegment(time.Now().UnixMilli(), func(v dailymodel.TimeSegment) {
		if v.Mode == "Focus" && !v.Break {
			observed = append(observed, dailymodel.DailySpan{Start: v.Start, End: v.End, Label: "Focus", Category: "Focus", Source: "Focus timer", Planned: false})
		}
		if v.Activity != "" {
			category := v.Activity
			if category == "Focus" {
				category = "Custom · Focus"
			}
			observed = append(observed, dailymodel.DailySpan{Start: v.Start, End: v.End, Label: category, Category: v.Activity, Source: "Activity clock", Planned: false})
		}
	})
	for _, m := range mind {
		if m.Kind == "Meditation" {
			observed = append(observed, dailymodel.DailySpan{Start: m.At - int64(m.Minutes)*60000, End: m.At, Label: m.Name, Category: "Meditation", Source: "Mind", Planned: false})
		}
	}
	plans := []DailyRecord{}
	apps := dailyAppSettings(items, records)
	records = CombineDeviceUsage(records, date.Location())
	digital := map[string]map[string]float64{}
	places := map[string][]platform.Fields{}
	var namedVisits []dailymodel.DailySpan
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
	prefs := DailyRecord{}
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
			namedVisits = append(namedVisits, dailymodel.DailySpan{Start: v.Start, End: v.End, Label: v.Title, Category: "Named visits", Source: v.Source, Planned: false})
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
		observed = append(observed, dailymodel.DailySpan{Start: v.Start, End: v.End, Label: v.Title, Category: cat, Source: source, Planned: false})
	}
	for i, t := range totals {
		d := date.AddDate(0, 0, i-count+1)
		lo, hi := d.UnixMilli(), d.AddDate(0, 0, 1).UnixMilli()
		values := t.Values
		sources := map[string]string{}
		cats := map[string]float64{}
		byCat := map[string][]dailymodel.DailySpan{}
		planned := []dailymodel.DailySpan{}
		actual := []dailymodel.DailySpan{}
		for _, span := range observed {
			if span.End <= lo || span.Start >= hi {
				continue
			}
			byCat[span.Category] = append(byCat[span.Category], span)
		}
		if xs := byCat["Sleep"]; len(xs) > 0 {
			chosen := dailymodel.DailySleep(xs)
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
		var visits []dailymodel.DailySpan
		for _, span := range namedVisits {
			if span.End > lo && span.Start < hi {
				visits = append(visits, span)
			}
		}
		if len(visits) > 0 {
			values["named places"] = dailymodel.DailyMinutes(visits, lo, hi)
			sources["named places"] = "Shared from this member’s Daily app"
			for _, v := range visits {
				from, to := max(lo, v.Start), min(hi, v.End)
				places[t.Day] = append(places[t.Day], platform.Fields{"name": v.Label, "start": from, "end": to, "focus": math.Round(dailymodel.DailyMinutes(byCat["Focus"], from, to)), "exercise": math.Round(dailymodel.DailyMinutes(byCat["Exercise"], from, to)), "work": math.Round(dailymodel.DailyMinutes(byCat["Work"], from, to))})
			}
		}
		for cat, spans := range byCat {
			n := dailymodel.DailyMinutes(spans, lo, hi)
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
			values["tracked"] = dailymodel.DailyMinutes(actual, lo, hi)
		}
		for _, v := range plans {
			start, end, ok := DailyOccurs(v, d)
			if !ok {
				continue
			}
			cat := v.Category
			if v.Kind == "shift" {
				cat = "Work"
			}
			p := dailymodel.DailySpan{Start: start, End: end, Label: v.Title, Category: cat, Source: v.Source, Planned: true}
			if cat == "Work" {
				planned = append(planned, p)
			}
			if i == count-1 {
				timeline = append(timeline, p)
			}
		}
		if len(planned) > 0 {
			values["planned"] = dailymodel.DailyMinutes(planned, lo, hi)
			if n, ok := values["work"]; ok {
				values["overtime"] = math.Max(0, n-values["planned"])
			}
		}
		if i == count-1 {
			timeline = append(timeline, actual...)
		}
		var moods, stresses, energies []float64
		var phone DailyRecord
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
			apps.Observe(phone, count-i-1, window, values)
			for k, n := range phone.Values {
				if slices.Contains([]string{"night", "longest", "activations", "unlocks", "launches", "switches", "workScreen", "meetingScreen", "pcScreen", "phoneScreen", "overlap"}, k) {
					values[k] = n
				}
			}
		}
		for key, series := range map[string][]float64{"mood": moods, "energy": energies, "stress": stresses} {
			if len(series) > 0 {
				values[key] = dailymodel.DailyMean(series)
			}
		}
		for k, v := range values {
			values[k] = math.Round(v*100) / 100
		}
		days = append(days, dailymodel.DailyDay{Day: t.Day, Values: values, Sources: sources, Categories: cats})
	}
	sort.SliceStable(timeline, func(i, j int) bool { return timeline[i].Start < timeline[j].Start })
	return platform.Fields{"digital": digital, "places": places, "brief": dailyBrief(days, prefs), "readings": DailyReadings(date, count, records), "days": days, "timeline": timeline, "suggestions": DailyAdvice(days, targets, prefs), "appTime": apps.report(date, count, prefs)}
}

// Compare completed days only. An absent measurement is never a zero.
func dailyBrief(days []dailymodel.DailyDay, prefs DailyRecord) []platform.Fields {
	brief := []platform.Fields{}
	if len(days) < 4 || prefs.Options["mode"] == "Passive" || !prefs.Permits("goalReview") {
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
		avg := dailymodel.DailyMean(values[:len(values)-1])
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
		brief = append(brief, platform.Fields{"title": fmt.Sprintf("Yesterday · %s %.0f%% %s usual", name, 100*math.Abs(yesterday-avg)/avg, trend),
			"evidence": fmt.Sprintf("%.1f%s compared with %.1f%s over the previous %d recorded days.", yesterday, unit, avg, unit, len(values)-1) + " " + advice, "action": action, "tab": tab})
		if len(brief) == 2 {
			break
		}
	}
	return brief
}

func DailyReadings(date time.Time, count int, records []DailyRecord) []platform.Fields {
	latest := map[string]DailyRecord{}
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
	result := []platform.Fields{}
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
		result = append(result, platform.Fields{"name": pair[1], "value": value, "at": v.Start, "source": source})
	}
	return result
}

func DailyAdvice(days []dailymodel.DailyDay, targets map[string]float64, prefs DailyRecord) []platform.Fields {
	out := []platform.Fields{}
	if prefs.Options["mode"] == "Passive" || len(days) < 8 {
		return out
	}
	complete := days[:len(days)-1]
	add := func(code string, n int, avg, goal float64, series []dailymodel.DailyDay) {
		switchKey := "goalReview"
		if strings.Contains(code, "/") {
			switchKey = "linksReview"
		}
		if !prefs.Permits(switchKey) {
			return
		}
		if slices.Contains(prefs.Steps, code) || prefs.Options["dismiss/"+code] == days[len(days)-1].Day {
			return
		}
		out = append(out, platform.Fields{"code": code, "count": n, "mean": math.Round(100*avg) / 100, "goal": goal, "from": series[0].Day, "to": series[len(series)-1].Day})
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
			add(metric, len(xs), dailymodel.DailyMean(xs), goal, week)
		}
	}
	if !prefs.Permits("linksReview") {
		return out
	}
	firstLink := len(out)
	for _, pair := range []dailymodel.DailyLink{
		{X: "sleep", Y: "focus", LabelX: "Sleep", UnitX: "h", LabelY: "focus", UnitY: "min", Experiment: "Plan a short focus block after breakfast", Next: false},
		{X: "sleep", Y: "mood", LabelX: "Sleep", UnitX: "h", LabelY: "mood", UnitY: "/5", Experiment: "Leave five quiet minutes after waking before checking messages", Next: false},
		{X: "exercise", Y: "energy", LabelX: "Exercise", UnitX: "min", LabelY: "energy", UnitY: "/5", Experiment: "Take a short walk after lunch if you feel up to it", Next: false},
		{X: "screen", Y: "sleep", LabelX: "Screen time", UnitX: "min", LabelY: "sleep", UnitY: "h", Experiment: "Try one screen-free wind-down", Next: false},
		{X: "meditation", Y: "mood", LabelX: "Meditation", UnitX: "min", LabelY: "mood", UnitY: "/5", Experiment: "Try a short breathing practice before your check-in", Next: false},
		{X: "work", Y: "focus", LabelX: "Work", UnitX: "min", LabelY: "focus", UnitY: "min", Experiment: "Reserve an uninterrupted work block", Next: false},
		{X: "steps", Y: "energy", LabelX: "Steps", UnitX: "", LabelY: "energy", UnitY: "/5", Experiment: "Take your next short call on foot if comfortable", Next: false},
		{X: "switches", Y: "focus", LabelX: "App switches", UnitX: "", LabelY: "focus", UnitY: "min", Experiment: "Try one task with messages muted", Next: false},
		{X: "longest", Y: "stress", LabelX: "Longest screen session", UnitX: "min", LabelY: "stress", UnitY: "/5", Experiment: "Plan a screen break and check in afterwards", Next: false},
		{X: "overtime", Y: "mood", LabelX: "Time beyond planned work", UnitX: "min", LabelY: "mood", UnitY: "/5", Experiment: "Set a reminder to wrap up work", Next: false},
		{X: "launches", Y: "stress", LabelX: "App opens", UnitX: "", LabelY: "stress", UnitY: "/5", Experiment: "Choose a fixed time to check messages", Next: false},
		{X: "screen", Y: "energy", LabelX: "Screen time", UnitX: "min", LabelY: "next-day energy", UnitY: "/5", Experiment: "Put your phone away during dinner", Next: true},
		{X: "distance", Y: "energy", LabelX: "Distance", UnitX: "km", LabelY: "energy", UnitY: "/5", Experiment: "Try a five-minute walk on a familiar route at a comfortable pace", Next: false},
		{X: "HRV", Y: "sleep", LabelX: "Heart rate variability", UnitX: "ms", LabelY: "next-day sleep", UnitY: "h", Experiment: "Keep your bedtime steady on your next worknight", Next: true},
		{X: "resting heart", Y: "energy", LabelX: "Resting pulse", UnitX: "bpm", LabelY: "energy", UnitY: "/5", Experiment: "Make space for a quiet break after lunch", Next: false},
		{X: "breathing", Y: "stress", LabelX: "Breathing rate", UnitX: "breaths/min", LabelY: "stress", UnitY: "/5", Experiment: "Step away from notifications for five minutes after your next meeting", Next: false},
		{X: "night", Y: "sleep", LabelX: "Late screen use", UnitX: "min", LabelY: "next-day sleep", UnitY: "h", Experiment: "Try a shorter evening screen window for a week", Next: true},
		{X: "named places", Y: "focus", LabelX: "Recorded visits", UnitX: "min", LabelY: "focus", UnitY: "min", Experiment: "Pick a quiet spot for your next 15 minutes of focused work", Next: false},
		{X: "workScreen", Y: "stress", LabelX: "Screens at work", UnitX: "min", LabelY: "stress", UnitY: "/5", Experiment: "Try a brief screen-free break between meetings", Next: false},
		{X: "focus", Y: "energy", LabelX: "Focus time", UnitX: "min", LabelY: "next-day energy", UnitY: "/5", Experiment: "Try a 20-minute focus block followed by a five-minute break", Next: true},
		{X: "sleep", Y: "HRV", LabelX: "Sleep", UnitX: "h", LabelY: "HRV", UnitY: "ms", Experiment: "Leave the last half hour before sleep free of screens", Next: false},
		{X: "coffee", Y: "sleep", LabelX: "Coffee entries", UnitX: "", LabelY: "next-day sleep", UnitY: "h", Experiment: "Try moving your last coffee earlier in the day", Next: true},
		{X: "work", Y: "stress", LabelX: "Work", UnitX: "min", LabelY: "next-day stress", UnitY: "/5", Experiment: "Reserve a break after your shift", Next: true},
	} {
		link, ok := pair.Summary(complete)
		if !ok {
			continue
		}
		code := pair.X + "/" + pair.Y
		if pair.Next {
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
