package main

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
)

// These reports compare only completed days with an actual measurement.
// Same-weekday forecasts are evaluated against prior observations in order.
func observedMedian(values []float64) float64 {
	ordered := slices.Clone(values)
	slices.Sort(ordered)
	n := len(ordered)
	if n == 0 {
		return 0
	}
	return (ordered[(n-1)/2] + ordered[n/2]) / 2
}
func coachPatterns(app string, days []healthDay, p map[string]string) []string {
	out := []string{}
	if len(days) < 2 {
		return out
	}
	current := days[len(days)-1]
	stamp, e := time.Parse(time.DateOnly, current.Day)
	if e != nil {
		return out
	}
	metric, unit := "focus", "min of focus"
	if app == "health" {
		metric = "sleep"
		unit = "h of sleep"
	}
	choices := map[string]string{"focus": "min of focus", "screen": "min of screen time", "work": "min of work", "planned": "planned min"}
	if app == "health" {
		choices = map[string]string{"sleep": "h of sleep", "exercise": "min of training", "steps": "steps", "protein": "g of protein", "water": "mL of water"}
	}
	if v := choices[p["outcome"]]; v != "" {
		metric = p["outcome"]
		unit = v
	}
	start, startErr := time.Parse(time.DateOnly, p["start"])
	duration, _ := strconv.Atoi(p["duration"])
	if duration < 3 || duration > 30 {
		duration = 14
	}
	completed := days[:len(days)-1]
	values := map[string]float64{}
	var working, rest, series, previousWeekday, errors []float64
	for _, d := range completed {
		n, ok := d.Values[metric]
		if !ok || n < 0 || n > 1e8 {
			continue
		}
		when, err := time.Parse(time.DateOnly, d.Day)
		if err != nil || !when.Before(stamp) {
			continue
		}
		if _, ok := values[d.Day]; ok {
			continue
		}
		values[d.Day] = n
		series = append(series, n)
		w := when.Weekday()
		if w == time.Saturday || w == time.Sunday && p["weekend"] != "fri-sat" || w == time.Friday && p["weekend"] == "fri-sat" {
			rest = append(rest, n)
		} else {
			working = append(working, n)
		}
		if w == stamp.Weekday() {
			if len(previousWeekday) >= 2 {
				errors = append(errors, math.Abs(n-observedMedian(previousWeekday)))
			}
			previousWeekday = append(previousWeekday, n)
		}
	}
	if p["experiment"] != "" && startErr == nil {
		var before, after []float64
		shift := ((duration + 6) / 7) * 7
		for i := 0; i < duration; i++ {
			at := start.AddDate(0, 0, i)
			x, ok := values[at.AddDate(0, 0, -shift).Format(time.DateOnly)]
			y, seen := values[at.Format(time.DateOnly)]
			if ok && seen {
				before = append(before, x)
				after = append(after, y)
			}
		}
		label := fmt.Sprintf("Experiment · %s · %d of %d comparable days", p["experiment"], len(before), duration)
		if len(before) >= 3 {
			label += fmt.Sprintf(". Median %.1f → %.1f %s on matched weekdays. A difference alone does not identify the cause.", observedMedian(before), observedMedian(after), unit)
		} else {
			label += ". Log at least three matching weekdays before drawing a comparison."
		}
		if !stamp.Before(start.AddDate(0, 0, duration)) {
			label += " Review the result and change or clear this experiment in preferences."
		}
		out = append(out, label)
	}
	if len(previousWeekday) >= 4 {
		out = append(out, fmt.Sprintf("Typical %s · %.1f %s in %d prior weeks. Median forecast error was %.1f over %d historical checks. Treat this as an estimate.", stamp.Weekday(), observedMedian(previousWeekday), unit, len(previousWeekday), observedMedian(errors), len(errors)))
	}
	if len(rest) >= 4 && len(working) >= 8 {
		out = append(out, fmt.Sprintf("Workdays versus weekends · %.1f versus %.1f %s. Medians cover %d and %d recorded days.", observedMedian(working), observedMedian(rest), unit, len(working), len(rest)))
	}
	if n := len(series); n >= 12 {
		earlier := series[:n-3]
		m := observedMedian(earlier)
		var deviations []float64
		for _, x := range earlier {
			deviations = append(deviations, math.Abs(x-m))
		}
		threshold := math.Max(math.Max(m*0.15, .1), observedMedian(deviations)*3)
		if m > 0 {
			above, below := true, true
			for _, x := range series[n-3:] {
				above = above && x > m+threshold
				below = below && x < m-threshold
			}
			if above || below {
				out = append(out, fmt.Sprintf("Three recent readings shifted from a typical %.1f to %.1f %s. Check sensor coverage and changes in routine before adjusting your goal.", m, observedMedian(series[n-3:]), unit))
			}
		}
	}
	return out
}
func filterCoachAdvice(tips []string, p map[string]string, now time.Time) []string {
	if until, err := time.Parse(time.RFC3339, p["resumeTips"]); err == nil && now.Before(until) {
		return []string{}
	}
	muted := strings.Split(strings.ToLower(p["hide"]), ",")
	visible := []string{}
	for _, tip := range tips {
		skip := false
		for _, k := range muted {
			if v := strings.TrimSpace(k); v != "" && strings.Contains(strings.ToLower(tip), v) {
				skip = true
				break
			}
		}
		if !skip {
			visible = append(visible, tip)
		}
	}
	return visible[:min(len(visible), 3)]
}

func coachTopic(text string) string {
	for _, key := range []string{"sleep", "steps", "exercise", "social", "screen", "focus", "work", "protein", "kcal", "water"} {
		if strings.Contains(strings.ToLower(text), key) {
			return key
		}
	}
	return "general"
}
func rankedCoachAdvice(tips []string, p map[string]string, stats fields, now time.Time) ([]string, []string) {
	type idea struct {
		value string
		rank  float64
	}
	var ranked []idea
	responses := []string{}
	for _, key := range []string{"sleep", "steps", "exercise", "social", "screen", "focus", "work", "protein", "kcal", "water", "general"} {
		if v := p["response/"+key]; v != "" {
			responses = append(responses, key+" · "+v)
		}
	}
	for _, tip := range tips {
		key := coachTopic(tip)
		state, at, _ := strings.Cut(p["response/"+key], " · ")
		when, _ := time.Parse(time.DateOnly, at)
		if state == "Dismiss" || state == "Defer" && now.Before(when.AddDate(0, 0, 2)) {
			continue
		}
		rank := 0.0
		if recent, ok := stats[key].(fields); ok {
			if n, ok := recent["observed"].(int); ok {
				rank += float64(n) / 7
			}
			if avg, ok := recent["weeklyMean"].(float64); ok {
				if baseline, ok := recent["baseline"].(float64); ok && baseline > 0 {
					rank += math.Min(1, math.Abs(avg/baseline-1))
				}
			}
		}
		if strings.Contains(strings.ToLower(p["goal"]), key) {
			rank += 1
		}
		if (key == "work" && strings.Contains(tip, "past your plan")) || key == "social" && strings.Contains(tip, "so far") || key == "sleep" && strings.Contains(tip, "short across") {
			rank += 1.3
		}
		if key == "kcal" && strings.Contains(strings.ToLower(p["goal"]), "eat") {
			rank++
		}
		if p["mode"] == "Recovery" && key == "sleep" || p["mode"] == "Exams" && key == "focus" {
			rank++
		}
		switch state {
		case "Accepted", "Tried", "Helped", "Kept":
			rank -= .7
		case "Unhelpful":
			rank -= 1.6
		}
		if key == "exercise" && p["time"] != "" {
			rank += .25
		}
		ranked = append(ranked, idea{tip, rank})
	}
	slices.SortStableFunc(ranked, func(a, b idea) int {
		if a.rank > b.rank {
			return -1
		}
		if b.rank > a.rank {
			return 1
		}
		return 0
	})
	final := []string{}
	for _, v := range ranked {
		final = append(final, v.value)
	}
	return filterCoachAdvice(final, p, now), responses
}

func goalProposal(app string, days []healthDay, p map[string]string) fields {
	if len(days) < 15 {
		return nil
	}
	key, metric, label := "focus", "focus", "focus minutes per day"
	if app == "health" {
		key = "training"
		metric = "exercise"
		label = "active days per week"
	}
	current, _ := strconv.Atoi(p[key])
	if current < 1 || p["mode"] == "Vacation" || p["mode"] == "Recovery" {
		return nil
	}
	var observed []float64
	active := 0
	for _, d := range days[len(days)-15 : len(days)-1] {
		if value, ok := d.Values[metric]; ok && value >= 0 {
			observed = append(observed, value)
			if value > 0 {
				active++
			}
		}
	}
	if len(observed) < 10 {
		return nil
	}
	candidate := int(math.Round(observedMedian(observed)/5) * 5)
	if app == "health" {
		candidate = int(math.Round(7 * float64(active) / float64(len(observed))))
		candidate = min(candidate, 7)
	}
	if candidate < 1 || candidate == current {
		return nil
	}
	// No large jumps. A missed reading is never interpreted as a day off.
	step := 5
	if app == "health" {
		step = 1
	}
	candidate = max(current-step, min(current+step, candidate))
	if candidate <= 0 || app == "health" && candidate > 7 {
		return nil
	}
	return fields{"key": key, "value": strconv.Itoa(candidate), "text": fmt.Sprintf("Adjust your target from %d to %d %s? Based on %d observed days in the last two weeks.", current, candidate, label, len(observed))}
}

func forecastSignals(app string, days []healthDay, p map[string]string) []string {
	out := []string{}
	if len(days) < 8 {
		return out
	}
	last := days[len(days)-1]
	keys := []string{"focus", "work", "screen"}
	if app == "health" {
		keys = []string{"sleep", "exercise", "heart", "steps"}
	}
	for _, key := range keys {
		var history []float64
		for _, d := range days[max(0, len(days)-29) : len(days)-1] {
			if v, ok := d.Values[key]; ok {
				history = append(history, v)
			}
		}
		if len(history) < 5 {
			continue
		}
		if _, ok := last.Values[key]; !ok && len(history) >= min(21, len(days)-2) {
			out = append(out, fmt.Sprintf("%s is missing today. Recent history includes %d readings. Check sync before interpreting the gap.", key, len(history)))
		}
		if key == "work" && observedMedian(history) > 0 && last.Values["planned"] > observedMedian(history)*1.2 {
			out = append(out, fmt.Sprintf("%.0f planned minutes versus %.0f typical work minutes across %d days. There may be little room for interruptions.", last.Values["planned"], observedMedian(history), len(history)))
		}
		if key == "screen" {
			target, _ := strconv.ParseFloat(p["screen"], 64)
			if target > 0 && last.Values[key] > 0 && last.Values[key] < target && observedMedian(history) >= target {
				count := 0
				for _, n := range history {
					if n > target {
						count++
					}
				}
				out = append(out, fmt.Sprintf("%.0f min of screen time left. You crossed this threshold on %d of %d recent measured days.", target-last.Values[key], count, len(history)))
			}
		}
	}
	return out[:min(3, len(out))]
}
