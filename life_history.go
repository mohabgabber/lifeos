package main

import (
	"cmp"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"
)

// Build retrospectives only in the caller's transaction. The values themselves
// are never persisted, so hiding an app, deleting a record or enabling a PIN
// immediately removes it from future views, including old years.
type historyMetric struct{ key, source, label, unit string }

var historyCatalog = []historyMetric{
	{"focus", "daily", "Focused time", "min"},
	{"clock-work", "daily", "Work clock", "min"},
	{"clock-learning", "daily", "Learning clock", "min"},
	{"clock-exercise", "daily", "Exercise clock", "min"},
	{"clock-travel", "daily", "Travel clock", "min"},
	{"clock-other", "daily", "Other timed activities", "min"},
	{"clock-break", "daily", "Timed breaks", "min"},
	{"done", "daily", "Tasks finished", ""},
	{"events", "daily", "Calendar entries", ""},
	{"xp", "daily", "Daily progress", "XP"},
	{"steps", "health", "Steps", ""},
	{"sleep", "health", "Sleep", "h"},
	{"meals", "health", "Meals recorded", ""},
	{"workouts", "health", "Workouts", ""},
	{"walking", "health", "Walking (includes estimates)", "km"},
	{"mood", "health", "Mood check-ins", ""},
	{"music", "music", "Listening time", "min"},
	{"podcast", "music", "Podcasts within listening time", "min"},
	{"cinema", "cinema", "Videos last watched", ""},
	{"study", "learning", "Active study", "min"},
	{"reading", "learning", "Reading time", "min"},
	{"reviews", "learning", "Card reviews", ""},
	{"recall", "learning", "Successful recalls", ""},
	{"academy", "learning", "Academy progress", "XP"},
	{"games", "hobbies", "Game sessions", ""},
	{"projects", "projects", "Project tasks finished", ""},
	{"milestones", "projects", "Project milestones", ""},
	{"expenses", "finance", "Expenses logged", ""},
	{"travel", "routes", "Travel recorded", "km"},
	{"routes", "routes", "Route days", ""},
	{"memories", "daily", "Saved memories", ""},
}

type lifeHistory struct {
	storyStart               string
	estimated                bool
	day                      time.Time
	today, date, month, year string
	data                     map[string]lifeMeasure
}

func newLifeHistory(day time.Time, today string) *lifeHistory {
	d := lifeKey(day)
	return &lifeHistory{"", false, day, today, d, d[:7], d[:4], map[string]lifeMeasure{}}
}

// Story windows are local civil dates and can straddle New Year and DST.
func (h *lifeHistory) includes(d string) bool {
	if len(d) != 10 {
		return false
	}
	if h.storyStart != "" {
		return d >= h.storyStart && d <= h.date
	}
	return d[:4] == h.year || d[5:] == h.date[5:]
}
func (h *lifeHistory) tally(k, d string, v float64) {
	if len(d) != 10 || d > h.today || (!h.includes(d) && !(h.storyStart == "" && (strings.HasPrefix(k, "clock-") || k == "podcast" || k == "focus") && d[:4] == h.day.AddDate(-1, 0, 0).Format("2006"))) || v <= 0 || math.IsNaN(v) || math.IsInf(v, 0) {
		return
	}
	if h.data[k] == nil {
		h.data[k] = lifeMeasure{}
	}
	h.data[k][d] += v
}
func (h *lifeHistory) at(k string, t time.Time, v float64) {
	if !t.IsZero() {
		h.tally(k, lifeKey(t.In(h.day.Location())), v)
	}
}
func (h *lifeHistory) stamp(k string, t int64, v float64) {
	if t > 0 {
		h.at(k, time.UnixMilli(t), v)
	}
}
func (h *lifeHistory) summarize(prefix string) fields {
	metrics := []fields{}
	sources := map[string]map[string]bool{}
	for _, m := range historyCatalog {
		total, best, peak, n := 0., "", 0., 0
		for d, v := range h.data[m.key] {
			if !strings.HasPrefix(d, prefix) {
				continue
			}
			if sources[d] == nil {
				sources[d] = map[string]bool{}
			}
			sources[d][m.source] = true
			n++
			total += v
			if v > peak || v == peak && d < best {
				best = d
				peak = v
			}
		}
		if n == 0 {
			continue
		}
		metric := fields{"key": m.key, "source": m.source, "label": m.label, "unit": m.unit, "value": math.Round(total*100) / 100, "days": n, "bestDay": best, "bestValue": math.Round(peak*100) / 100}
		if (len(prefix) == 4 || len(prefix) == 7) && (strings.HasPrefix(m.key, "clock-") || m.key == "podcast" || m.key == "focus") {
			previous := h.day.AddDate(-1, 0, 0).Format("2006")
			if len(prefix) == 7 {
				month, _ := time.Parse("2006-01", prefix)
				previous = month.AddDate(0, -1, 0).Format("2006-01")
			}
			prior := 0.
			recorded := 0
			for d, v := range h.data[m.key] {
				if strings.HasPrefix(d, previous) {
					prior += v
					recorded++
				}
			}
			metric["previousPeriod"] = previous
			if recorded > 0 {
				metric["previousValue"] = math.Round(prior*100) / 100
				metric["previousDays"] = recorded
			}
		}
		metrics = append(metrics, metric)
	}
	dates := make([]string, 0, len(sources))
	for d := range sources {
		dates = append(dates, d)
	}
	slices.Sort(dates)
	best := ""
	for _, d := range dates {
		if len(sources[d]) > len(sources[best]) {
			best = d
		}
	}
	return fields{"days": len(dates), "bestDay": best, "dates": dates, "metrics": metrics}
}
func (h *lifeHistory) write(out fields) *lifePanel {
	p := panel(h.year+" Wrapped", "Choose a month to revisit the day with the most recorded sources. Only available records count.")
	months := []fields{}
	for i := 1; i <= 12; i++ {
		key := fmt.Sprintf("%s-%02d", h.year, i)
		summary := h.summarize(key)
		if summary["days"] == 0 {
			continue
		}
		summary["month"] = key
		months = append(months, summary)
		p.row(time.Month(i).String(), fmt.Sprintf("%d days recorded · %s", summary["days"], summary["bestDay"]), lifeAction("date", summary["bestDay"].(string)))
	}
	if len(months) == 0 {
		p.row("No records this year", "Try another year or check your included sources.")
	}
	for k, v := range h.summarize(h.year) {
		out[k] = v
	}
	out["year"] = h.day.Year()
	out["months"] = months
	out["monthDays"] = h.summarize(h.month)["dates"]
	anniversaries := map[string][]string{}
	for _, m := range historyCatalog {
		for d, v := range h.data[m.key] {
			if d[5:] == h.date[5:] && d < h.date {
				anniversaries[d] = append(anniversaries[d], strings.TrimSpace(m.label+" · "+lifeNum(v)+" "+m.unit))
			}
		}
	}
	dates := []string{}
	for d := range anniversaries {
		dates = append(dates, d)
	}
	slices.Sort(dates)
	slices.Reverse(dates)
	on := []fields{}
	for _, d := range dates {
		on = append(on, fields{"day": d, "title": d, "detail": strings.Join(anniversaries[d], " · ")})
	}
	out["onThisDay"] = on
	return p
}

// Walk the encrypted source in order without imposing the dashboard's recent
// record cap. All callers must pass a currently available, authorized source.
func lifeHistoryItems(a appRequest, kinds []string, visit func(appItem) error) error {
	rows, e := a.tx.QueryContext(a.ctx, appItemQuery+" AND i.owner=$2 AND i.kind=ANY($3::text[]) AND (i.audience='private' OR i.app='daily' AND i.kind='event' AND i.audience='household') ORDER BY i.id", a.App, a.ID, kinds)
	if e != nil {
		return e
	}
	defer rows.Close()
	for rows.Next() {
		item, err := a.readItem(rows)
		if err != nil {
			return err
		}
		if err = visit(item); err != nil {
			return err
		}
	}
	return rows.Err()
}

func (h *lifeHistory) health(a, daily appRequest, p *lifePanel, full bool) error {
	walk := lifeMeasure{}
	loc := h.day.Location()
	entries := map[string][]healthRow{}
	err := lifeHistoryItems(a, []string{"entry"}, func(x appItem) error {
		var v healthEntry
		if err := json.Unmarshal(x.Data, &v); err != nil {
			return err
		}
		at := v.At
		if full && v.Type != "steps" && v.Type != "workout" {
			return nil
		}
		if v.Type == "sleep" || v.Type == "steps" {
			// Bucket first. healthDays resolves duplicate sensors and manual overrides,
			// using local day boundaries including DST days.
			t := at.In(loc)
			cursor := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, loc)
			for count := 0; count < 367 && (count == 0 || cursor.Before(v.End)); count++ {
				d := lifeKey(cursor)
				if full || h.includes(d) {
					entries[d] = append(entries[d], healthRow{x.ID, x.Version, x.Changed, v})
				}
				cursor = cursor.AddDate(0, 0, 1)
			}
		}
		switch v.Type {
		case "sleep":
			at = v.End.Add(-time.Millisecond)
		case "meal":
			h.at("meals", at, 1)
		case "workout":
			h.at("workouts", at, 1)
			if strings.Contains(strings.ToLower(v.Name), "walk") {
				d := lifeKey(at.In(loc))
				walk[d] += v.Distance
				if _, exists := entries[d]; !exists {
					entries[d] = nil
				}
			}
		default:
			return nil
		}
		if lifeKey(at.In(loc)) != h.date {
			return nil
		}
		title := v.Name
		if title == "" {
			title = v.Type
		}
		detail := v.Type
		if v.End.After(v.At) {
			detail += fmt.Sprintf(" · %d min", int(v.End.Sub(v.At).Minutes()))
		}
		start := max(h.day.UnixMilli(), v.At.UnixMilli())
		p.row(title, time.UnixMilli(start).In(loc).Format("15:04")+" · "+detail, fields{"at": start, "end": v.End.UnixMilli(), "app": "health", "kind": v.Type, "id": x.ID})
		return nil
	})
	if err != nil {
		return err
	}

	sensors := map[string][]dailyRecord{}
	sensorKinds := []string{"measurement", "activity"}
	if !full {
		sensorKinds = append(sensorKinds, "sleep")
	}
	err = lifeHistoryItems(daily, sensorKinds, func(x appItem) error {
		var v dailyRecord
		if e := json.Unmarshal(x.Data, &v); e != nil {
			return e
		}
		if v.Kind == "measurement" && v.Category != "steps" {
			return nil
		}
		start := time.UnixMilli(v.Start).In(loc)
		cursor := time.Date(start.Year(), start.Month(), start.Day(), 0, 0, 0, 0, loc)
		for count := 0; count < 367 && (count == 0 || cursor.UnixMilli() < v.End); count++ {
			d := lifeKey(cursor)
			if full || h.includes(d) {
				sensors[d] = append(sensors[d], v)
				if _, ok := entries[d]; !ok {
					entries[d] = nil
				}
			}
			cursor = cursor.AddDate(0, 0, 1)
		}
		return nil
	})
	if err != nil {
		return err
	}
	for d, group := range entries {
		date, _ := time.ParseInLocation(time.DateOnly, d, loc)
		v := dailyReport(date, 1, sensors[d], group, nil, focusState{}, nil, nil)["days"].([]dailyDay)[0].Values
		if !full && d == h.date {
			// Show the reconciled sleep duration only when there is no editable Health
			// sleep entry on this date. Never manufacture a Health record id.
			hasSleep := false
			for _, row := range p.Rows {
				if row["kind"] == "sleep" {
					hasSleep = true
					break
				}
			}
			if v["sleep"] > 0 && !hasSleep {
				p.row(lifeNum(v["sleep"])+" h asleep", "Recorded sleep", fields{"app": "health", "kind": "sleep", "at": date.AddDate(0, 0, 1).UnixMilli()})
			}
			for _, sample := range sensors[d] {
				if sample.Kind == "activity" && sample.Source == "Health Connect" && lifeKey(time.UnixMilli(sample.Start).In(loc)) == h.date {
					p.row(sample.Title, time.UnixMilli(sample.Start).In(loc).Format("15:04")+" · Health Connect", fields{"app": "health", "kind": "workout", "at": sample.Start, "end": sample.End})
				}
			}
		}
		km := max(v["Walking km"], walk[d])
		if km == 0 && v["steps"] > 0 {
			km = v["steps"] * 0.00072
			h.estimated = true
		}
		if km > 0 {
			if full {
				if h.data["walking"] == nil {
					h.data["walking"] = lifeMeasure{}
				}
				h.data["walking"][d] = km
			} else {
				h.tally("walking", d, km)
			}
		}
		for _, sample := range sensors[d] {
			if sample.Kind == "activity" && sample.Source == "Health Connect" && lifeKey(time.UnixMilli(sample.Start).In(loc)) == d {
				h.tally("workouts", d, 1)
			}
		}
		h.tally("steps", d, v["steps"])
		h.tally("sleep", d, v["sleep"])
		if d == h.date && v["steps"] > 0 {
			p.row(lifeNum(v["steps"])+" steps", "Recorded daily total", fields{"app": "health", "kind": "steps", "at": date.AddDate(0, 0, 1).UnixMilli()})
		}
	}
	return nil
}

// A gap describes absence of visible events only. Never infer sleep, absence
// or a specific missing source. Daily totals have no real timestamp.
func (h *lifeHistory) timeline(p *lifePanel, out fields, now time.Time) {
	start, stop := h.day.UnixMilli(), h.day.AddDate(0, 0, 1).UnixMilli()
	slices.SortStableFunc(p.Rows, func(a, b fields) int { return cmp.Compare(a["at"].(int64), b["at"].(int64)) })
	gaps := []fields{}
	cursor := start
	gap := func(t int64) {
		if t-cursor >= 90*60000 {
			gaps = append(gaps, fields{"start": cursor, "end": t})
		}
	}
	for _, v := range p.Rows {
		app, _ := v["app"].(string)
		if v["source"] == nil {
			v["source"] = app
		}
		if v["kind"] == nil {
			v["kind"] = app
		}
		v["detail"] = v["text"]
		at := v["at"].(int64)
		if at >= stop {
			v["allDay"] = true
			continue
		}
		if at > now.UnixMilli() {
			continue
		}
		gap(at)
		cursor = max(cursor, at)
		if end, _ := v["end"].(int64); end > at {
			cursor = max(cursor, min(stop, end))
		} else {
			delete(v, "end")
		}
	}
	gap(min(now.UnixMilli(), stop))
	out["events"] = p.Rows
	out["gaps"] = gaps
	out["dayStart"] = start
	out["dayEnd"] = stop
}

// A collaborative project contributes only tasks assigned to this member.
// Unassigned tasks count only in the current member's own projects.
func lifeProjectHistory(a appRequest, visit func(appItem, projectTask) error) error {
	rows, e := a.tx.QueryContext(a.ctx, appItemQuery+" AND i.kind='project' AND (i.owner=$2 OR i.audience='collaborative')", a.App, a.ID)
	if e != nil {
		return e
	}
	defer rows.Close()
	for rows.Next() {
		x, err := a.readItem(rows)
		if err != nil {
			return err
		}
		p := projectRecord{x: x}
		if err = json.Unmarshal(x.Data, &p.projectData); err != nil {
			return err
		}

		for _, t := range p.Tasks {
			if !lifeTaskVisible(p, t, a.ID) {
				continue
			}
			if err = visit(x, t); err != nil {
				return err
			}
		}
	}
	return rows.Err()
}

// Aggregate on the server in the member's local time. Load titles once, and
// only for recordings played on the requested date. Repeated plays with a
// break are separate events; consecutive playback heartbeats are one session.
func (h *lifeHistory) listens(a appRequest, history *lifePanel) error {
	settings, err := musicOptionsOf(a)
	if err != nil || !settings.History {
		return err
	}
	loc := h.day.Location()
	base := " FROM music_listens t JOIN lifeos_item i ON i.id=t.item AND i.app='music' JOIN members m ON m.id=i.owner AND m.active WHERE t.member=$1 AND (i.owner=$1 OR i.audience='household') AND i.kind IN ('track','episode')"
	rows, err := a.tx.QueryContext(a.ctx, "SELECT to_char(t.at_time AT TIME ZONE $2,'YYYY-MM-DD') AS day,sum(t.seconds),coalesce(sum(t.seconds) FILTER (WHERE i.kind='episode'),0)"+base+" GROUP BY 1", a.ID, loc.String())
	if err != nil {
		return err
	}
	for rows.Next() {
		var d string
		var n, podcasts float64
		if err = rows.Scan(&d, &n, &podcasts); err != nil {
			rows.Close()
			return err
		}
		h.tally("music", d, n/60)
		h.tally("podcast", d, podcasts/60)
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return err
	}
	rows, err = a.tx.QueryContext(a.ctx, "SELECT t.item,t.at_time,t.seconds"+base+" AND t.at_time>=$2 AND t.at_time<$3 ORDER BY t.at_time,t.item", a.ID, h.day, h.day.AddDate(0, 0, 1))
	if err != nil {
		return err
	}
	type play struct {
		item     string
		at, last int64
		seconds  float64
	}
	var plays []play
	ids := []string{}
	seen := map[string]bool{}
	for rows.Next() {
		var id string
		var at time.Time
		var n float64
		if err = rows.Scan(&id, &at, &n); err != nil {
			rows.Close()
			return err
		}
		if !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
		start := max(h.day.UnixMilli(), at.UnixMilli()-int64(n*1000))
		if i := len(plays) - 1; i >= 0 && plays[i].item == id && start-plays[i].last < 90000 {
			plays[i].seconds += n
			plays[i].last = at.UnixMilli()
		} else {
			plays = append(plays, play{id, start, at.UnixMilli(), n})
		}
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return err
	}
	if len(ids) == 0 {
		return nil
	}
	rows, err = a.tx.QueryContext(a.ctx, appItemQuery+" AND i.id=ANY($3::text[]) AND i.kind IN ('track','episode') AND (i.owner=$2 OR i.audience='household')", a.App, a.ID, ids)
	if err != nil {
		return err
	}
	defer rows.Close()
	titles := map[string]string{}
	kinds := map[string]string{}
	for rows.Next() {
		x, e := a.readItem(rows)
		if e != nil {
			return e
		}
		var tag musicTags
		if e = json.Unmarshal(x.Data, &tag); e != nil {
			return e
		}
		if tag.Title == "" {
			tag.Title = x.Kind
		}
		titles[x.ID] = tag.Title
		kinds[x.ID] = x.Kind
	}
	if err = rows.Err(); err != nil {
		return err
	}
	for _, v := range plays {
		if title, ok := titles[v.item]; ok {
			history.row(title, time.UnixMilli(v.at).In(loc).Format("15:04")+" · "+lifeNum(v.seconds/60)+" min", fields{"app": "music", "kind": kinds[v.item], "id": v.item, "at": v.at, "end": v.last})
		}
	}
	return nil
}

func lifeTaskVisible(p projectRecord, t projectTask, member string) bool {
	return p.role(member) != "" && t.Stage == "Done" && len(t.Completed) >= 10 && (t.Assignee == member || t.Assignee == "" && p.x.owner == member)
}
