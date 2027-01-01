package records

import (
	"fmt"
	dailymodel "lifeos/backend/daily/model"
	healthmodel "lifeos/backend/health/model"
	"lifeos/backend/internal/platform"
	"slices"
	"strings"
	"time"
)

type QualityData map[string]*dailymodel.QualityEvidence

func (q QualityData) Record(metric, source string, start, end, changed int64, amount float64) {
	if start <= 0 {
		return
	}
	if q[metric] == nil {
		q[metric] = &dailymodel.QualityEvidence{Sources: map[string]bool{}, Exact: map[string]bool{}}
	}
	v := q[metric]
	if source == "" {
		source = "Manual entry"
	}
	v.Sources[source] = true
	v.Latest = max(v.Latest, changed)
	v.Reading = max(v.Reading, start, end)
	key := fmt.Sprintf("%d/%d/%g/%s", start, end, amount, source)
	if v.Exact[key] {
		v.Repeats++
	}
	v.Exact[key] = true
	if end > start {
		v.Intervals = append(v.Intervals, dailymodel.DailySpan{Start: start, End: end})
	}
}

func (q QualityData) Daily(items []platform.AppItem, records []DailyRecord, since, now int64) {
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
		q.Record(kind, v.Source, v.Start, min(v.End, now), items[i].Changed.UnixMilli(), v.Value)
	}
}

func (q QualityData) Health(rows []healthmodel.HealthRow, since, now int64) {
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
			q.Record(metric, v.Source, v.At.UnixMilli(), min(v.End.UnixMilli(), now), row.Changed.UnixMilli(), v.Value)
		}
	}
}

func LifeQuality(q QualityData, days []healthmodel.HealthDay, now time.Time, health bool) []*dailymodel.LifePanel {
	today := dailymodel.LifeKey(now)
	since := dailymodel.LifeShift(today, -13)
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
	check := dailymodel.Panel("Tracking check", "Last 14 days. Only patterns with recent evidence trigger a reminder. Missing readings are not zero.")
	metrics := dailymodel.Panel("Coverage by metric", "Select a metric to manage sources. Empty bars show missing days. Overlap is time covered by multiple intervals before source reconciliation.")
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
			for name := range v.Sources {
				sources = append(sources, name)
			}
			slices.Sort(sources)
			text += " · " + strings.Join(sources, ", ")
			if v.Latest > 0 {
				text += " · synced " + time.UnixMilli(v.Latest).In(now.Location()).Format("2 Jan 15:04")
			}
			var minutes float64
			for _, s := range v.Intervals {
				minutes += float64(s.End-s.Start) / 60000
			}
			overlap := minutes - dailymodel.DailyMinutes(v.Intervals, 0, now.UnixMilli())
			if overlap >= 1 {
				text += fmt.Sprintf(" · %.0f min overlapping", overlap)
			}
			if v.Repeats > 0 {
				text += fmt.Sprintf(" · %d possible duplicate samples", v.Repeats)
			}
		} else if n > 0 {
			text += " · calculated from recorded activity"
		}
		if len(recent) >= 7 && slices.Contains([]string{"screen", "steps", "sleep", "heart"}, key) && last < dailymodel.LifeShift(today, -1) {
			check.Row(key+" · last recorded "+last, "Check permission on the collecting device and retry sync.", dailymodel.LifeAction("sources", ""))
		}
		if len(recent) >= 8 && last == today {
			slices.Sort(recent)
			high := recent[3*len(recent)/4]
			low := recent[len(recent)/4]
			sample := days[len(days)-1].Values[key]
			if sample > high+max(3*(high-low), high*.6) && high > 0 {
				check.Row(key+" · unusual reading", "Today’s "+dailymodel.LifeNum(sample)+" is above your usual range. Check for duplicate logs or a unit change before relying on this value.", dailymodel.LifeAction("sources", ""))
			}
		}
		metrics.Row(key, text, platform.Fields{"bars": series}, dailymodel.LifeAction("sources", ""))
	}
	if len(check.Rows) == 0 {
		if len(q) == 0 {
			check.Row("Waiting for readings", "Connect a source, or add your first entry.", dailymodel.LifeAction("sources", ""))
		} else {
			check.Row("No recent gaps detected", "Intermittent records and new sources may need more history. Review the coverage below.")
		}
	}
	check.Row("Review sources", "Check the collecting device and its permissions.", dailymodel.LifeAction("sources", ""))
	return []*dailymodel.LifePanel{check, metrics}
}
