package records

import (
	"fmt"
	dailymodel "lifeos/backend/daily/model"
	healthmodel "lifeos/backend/health/model"
	"lifeos/backend/internal/platform"
	"math"
	"strconv"
	"time"
)

func CoachPatterns(app string, days []healthmodel.HealthDay, p map[string]string) []string {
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
				errors = append(errors, math.Abs(n-dailymodel.ObservedMedian(previousWeekday)))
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
			label += fmt.Sprintf(". Median %.1f → %.1f %s on matched weekdays. A difference alone does not identify the cause.", dailymodel.ObservedMedian(before), dailymodel.ObservedMedian(after), unit)
		} else {
			label += ". Log at least three matching weekdays before drawing a comparison."
		}
		if !stamp.Before(start.AddDate(0, 0, duration)) {
			label += " Review the result and change or clear this experiment in preferences."
		}
		out = append(out, label)
	}
	if len(previousWeekday) >= 4 {
		out = append(out, fmt.Sprintf("Typical %s · %.1f %s in %d prior weeks. Median forecast error was %.1f over %d historical checks. Treat this as an estimate.", stamp.Weekday(), dailymodel.ObservedMedian(previousWeekday), unit, len(previousWeekday), dailymodel.ObservedMedian(errors), len(errors)))
	}
	if len(rest) >= 4 && len(working) >= 8 {
		out = append(out, fmt.Sprintf("Workdays versus weekends · %.1f versus %.1f %s. Medians cover %d and %d recorded days.", dailymodel.ObservedMedian(working), dailymodel.ObservedMedian(rest), unit, len(working), len(rest)))
	}
	if n := len(series); n >= 12 {
		earlier := series[:n-3]
		m := dailymodel.ObservedMedian(earlier)
		var deviations []float64
		for _, x := range earlier {
			deviations = append(deviations, math.Abs(x-m))
		}
		threshold := math.Max(math.Max(m*0.15, .1), dailymodel.ObservedMedian(deviations)*3)
		if m > 0 {
			above, below := true, true
			for _, x := range series[n-3:] {
				above = above && x > m+threshold
				below = below && x < m-threshold
			}
			if above || below {
				out = append(out, fmt.Sprintf("Three recent readings shifted from a typical %.1f to %.1f %s. Check sensor coverage and changes in routine before adjusting your goal.", m, dailymodel.ObservedMedian(series[n-3:]), unit))
			}
		}
	}
	return out
}

func GoalProposal(app string, days []healthmodel.HealthDay, p map[string]string) platform.Fields {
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
	candidate := int(math.Round(dailymodel.ObservedMedian(observed)/5) * 5)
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
	return platform.Fields{"key": key, "value": strconv.Itoa(candidate), "text": fmt.Sprintf("Adjust your target from %d to %d %s? Based on %d observed days in the last two weeks.", current, candidate, label, len(observed))}
}

func ForecastSignals(app string, days []healthmodel.HealthDay, p map[string]string) []string {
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
		if key == "work" && dailymodel.ObservedMedian(history) > 0 && last.Values["planned"] > dailymodel.ObservedMedian(history)*1.2 {
			out = append(out, fmt.Sprintf("%.0f planned minutes versus %.0f typical work minutes across %d days. There may be little room for interruptions.", last.Values["planned"], dailymodel.ObservedMedian(history), len(history)))
		}
		if key == "screen" {
			target, _ := strconv.ParseFloat(p["screen"], 64)
			if target > 0 && last.Values[key] > 0 && last.Values[key] < target && dailymodel.ObservedMedian(history) >= target {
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
