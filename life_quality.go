package main

import (
	"fmt"
	"slices"
	"strings"
	"time"
)

// Quality describes the source rows behind the same reconciled totals used for
// awards. Missing days are never silently counted as zero or marked as failures.
type qualityEvidence struct {
	sources         map[string]bool
	intervals       []dailySpan
	exact           map[string]bool
	repeats         int
	latest, reading int64
}
type qualityData map[string]*qualityEvidence

func (q qualityData) record(metric, source string, start, end, changed int64, amount float64) {
	if start <= 0 {
		return
	}
	if q[metric] == nil {
		q[metric] = &qualityEvidence{sources: map[string]bool{}, exact: map[string]bool{}}
	}
	v := q[metric]
	if source == "" {
		source = "Manual entry"
	}
	v.sources[source] = true
	v.latest = max(v.latest, changed)
	v.reading = max(v.reading, start, end)
	key := fmt.Sprintf("%d/%d/%g/%s", start, end, amount, source)
	if v.exact[key] {
		v.repeats++
	}
	v.exact[key] = true
	if end > start {
		v.intervals = append(v.intervals, dailySpan{Start: start, End: end})
	}
}
func (q qualityData) daily(items []appItem, records []dailyRecord, since, now int64) {
	for i, v := range records {
		if i >= len(items) || !items[i].Owned || v.Start > now || max(v.Start, v.End) < since {
			continue
		}
		kind := v.Kind
		switch kind {
		case "usage":
			kind = "screen"
		case "sleep", "work", "browser", "activity":
		case "measurement":
			kind = v.Category
		case "task":
			if !v.Done {
				continue
			}
			kind = "completed"
		default:
			continue
		}
		q.record(kind, v.Source, v.Start, min(v.End, now), items[i].Changed.UnixMilli(), v.Value)
	}
}
func (q qualityData) health(rows []healthRow, since, now int64) {
	for _, row := range rows {
		v := row.Entry
		if v.At.UnixMilli() > now || max(v.At.UnixMilli(), v.End.UnixMilli()) < since {
			continue
		}
		keys := []string{v.Type}
		switch v.Type {
		case "recipe", "routine":
			continue
		case "measurement", "custom":
			keys = []string{v.Name + " · " + v.Unit}
		case "meal":
			keys = []string{"kcal", "protein", "carbs", "fat", "meals"}
		case "workout":
			keys = []string{"exercise", "distance", "active kcal"}
		}
		for _, metric := range keys {
			q.record(metric, v.Source, v.At.UnixMilli(), min(v.End.UnixMilli(), now), row.Changed.UnixMilli(), v.Value)
		}
	}
}
func lifeQuality(q qualityData, days []healthDay, now time.Time, health bool) []*lifePanel {
	today := lifeKey(now)
	since := lifeShift(today, -13)
	keys := []string{"screen", "focus", "work", "completed"}
	if health {
		keys = []string{"steps", "sleep", "exercise", "water", "meals", "heart"}
	}
	collect := func(k string) {
		if !slices.Contains(keys, k) && !strings.Contains(k, "/") && !strings.HasPrefix(k, "during:") && !slices.Contains([]string{"overBudget", "budgetTracked", "morning", "priority", "priorities", "windDown", "rest", "tasks", "tomorrow", "breaks"}, k) {
			keys = append(keys, k)
		}
	}
	for _, d := range days {
		if d.Day >= since {
			for k := range d.Values {
				collect(k)
			}
		}
	}
	for k := range q {
		collect(k)
	}
	slices.Sort(keys)
	check := panel("Tracking check", "Last 14 days. Only patterns with recent evidence trigger a reminder. Missing readings are not zero.")
	metrics := panel("Coverage by metric", "Select a metric to manage sources. Empty bars show missing days. Overlap is time covered by multiple intervals before source reconciliation.")
	for _, key := range keys {
		v := q[key]
		_, n, series := lifeStats(days, key, since, today)
		text := fmt.Sprintf("%d of 14 days", n)
		var recent []float64
		last := ""
		for _, day := range days {
			if val, ok := day.Values[key]; ok && day.Day >= since {
				last = day.Day
				if day.Day < today {
					recent = append(recent, val)
				}
			}
		}
		if last != "" {
			text += " · latest " + last
		}
		if v != nil {
			sources := []string{}
			for name := range v.sources {
				sources = append(sources, name)
			}
			slices.Sort(sources)
			text += " · " + strings.Join(sources, ", ")
			if v.latest > 0 {
				text += " · synced " + time.UnixMilli(v.latest).In(now.Location()).Format("2 Jan 15:04")
			}
			var minutes float64
			for _, s := range v.intervals {
				minutes += float64(s.End-s.Start) / 60000
			}
			overlap := minutes - dailyMinutes(v.intervals, 0, now.UnixMilli())
			if overlap >= 1 {
				text += fmt.Sprintf(" · %.0f min overlapping", overlap)
			}
			if v.repeats > 0 {
				text += fmt.Sprintf(" · %d possible duplicate samples", v.repeats)
			}
		} else if n > 0 {
			text += " · calculated from recorded activity"
		}
		if len(recent) >= 7 && slices.Contains([]string{"screen", "steps", "sleep", "heart"}, key) && last < lifeShift(today, -1) {
			check.row(key+" · last recorded "+last, "Check permission on the collecting device and retry sync.", lifeAction("sources", ""))
		}
		if len(recent) >= 8 && last == today {
			slices.Sort(recent)
			high := recent[3*len(recent)/4]
			low := recent[len(recent)/4]
			sample := days[len(days)-1].Values[key]
			if sample > high+max(3*(high-low), high*.6) && high > 0 {
				check.row(key+" · unusual reading", "Today’s "+lifeNum(sample)+" is above your usual range. Check for duplicate logs or a unit change before relying on this value.", lifeAction("sources", ""))
			}
		}
		metrics.row(key, text, fields{"bars": series}, lifeAction("sources", ""))
	}
	if len(check.Rows) == 0 {
		if len(q) == 0 {
			check.row("Waiting for readings", "Connect a source, or add your first entry.", lifeAction("sources", ""))
		} else {
			check.row("No recent gaps detected", "Intermittent records and new sources may need more history. Review the coverage below.")
		}
	}
	check.row("Review sources", "Check the collecting device and its permissions.", lifeAction("sources", ""))
	return []*lifePanel{check, metrics}
}
