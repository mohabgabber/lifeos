package records

import (
	"cmp"
	"encoding/json"
	"fmt"
	dailymodel "lifeos/backend/daily/model"
	healthmodel "lifeos/backend/health/model"
	"lifeos/backend/internal/platform"
	musicmodel "lifeos/backend/music/model"
	"math"
	"slices"
	"strings"
	"time"
)

type lifeHistory struct {
	StoryStart               string `json:"-"`
	Estimated                bool   `json:"-"`
	day                      time.Time
	Today, Date, Month, Year string                            `json:"-"`
	Data                     map[string]dailymodel.LifeMeasure `json:"-"`
}

func NewLifeHistory(day time.Time, today string) *lifeHistory {
	d := dailymodel.LifeKey(day)
	return &lifeHistory{"", false, day, today, d, d[:7], d[:4], map[string]dailymodel.LifeMeasure{}}
}

// Story windows are local civil dates and can straddle New Year and DST.
func (h *lifeHistory) includes(d string) bool {
	if len(d) != 10 {
		return false
	}
	if h.StoryStart != "" {
		return d >= h.StoryStart && d <= h.Date
	}
	return d[:4] == h.Year || d[5:] == h.Date[5:]
}

func (h *lifeHistory) Tally(k, d string, v float64) {
	if len(d) != 10 || d > h.Today || (!h.includes(d) && !(h.StoryStart == "" && (strings.HasPrefix(k, "clock-") || k == "podcast" || k == "focus") && d[:4] == h.day.AddDate(-1, 0, 0).Format("2006"))) || v <= 0 || math.IsNaN(v) || math.IsInf(v, 0) {
		return
	}
	if h.Data[k] == nil {
		h.Data[k] = dailymodel.LifeMeasure{}
	}
	h.Data[k][d] += v
}

func (h *lifeHistory) At(k string, t time.Time, v float64) {
	if !t.IsZero() {
		h.Tally(k, dailymodel.LifeKey(t.In(h.day.Location())), v)
	}
}

func (h *lifeHistory) Stamp(k string, t int64, v float64) {
	if t > 0 {
		h.At(k, time.UnixMilli(t), v)
	}
}

func (h *lifeHistory) Summarize(prefix string) platform.Fields {
	metrics := []platform.Fields{}
	sources := map[string]map[string]bool{}
	for _, m := range dailymodel.HistoryCatalog {
		total, best, peak, n := 0., "", 0., 0
		for d, v := range h.Data[m.Key] {
			if !strings.HasPrefix(d, prefix) {
				continue
			}
			if sources[d] == nil {
				sources[d] = map[string]bool{}
			}
			sources[d][m.Source] = true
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
		metric := platform.Fields{"key": m.Key, "source": m.Source, "label": m.Label, "unit": m.Unit, "value": math.Round(total*100) / 100, "days": n, "bestDay": best, "bestValue": math.Round(peak*100) / 100}
		if (len(prefix) == 4 || len(prefix) == 7) && (strings.HasPrefix(m.Key, "clock-") || m.Key == "podcast" || m.Key == "focus") {
			previous := h.day.AddDate(-1, 0, 0).Format("2006")
			if len(prefix) == 7 {
				month, _ := time.Parse("2006-01", prefix)
				previous = month.AddDate(0, -1, 0).Format("2006-01")
			}
			prior := 0.
			recorded := 0
			for d, v := range h.Data[m.Key] {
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
	return platform.Fields{"days": len(dates), "bestDay": best, "dates": dates, "metrics": metrics}
}

func (h *lifeHistory) Write(out platform.Fields) *dailymodel.LifePanel {
	p := dailymodel.Panel(h.Year+" Wrapped", "Choose a month to revisit the day with the most recorded sources. Only available records count.")
	months := []platform.Fields{}
	for i := 1; i <= 12; i++ {
		key := fmt.Sprintf("%s-%02d", h.Year, i)
		summary := h.Summarize(key)
		if summary["days"] == 0 {
			continue
		}
		summary["month"] = key
		months = append(months, summary)
		p.Row(time.Month(i).String(), fmt.Sprintf("%d days recorded · %s", summary["days"], summary["bestDay"]), dailymodel.LifeAction("date", summary["bestDay"].(string)))
	}
	if len(months) == 0 {
		p.Row("No records this year", "Try another year or check your included sources.")
	}
	for k, v := range h.Summarize(h.Year) {
		out[k] = v
	}
	out["year"] = h.day.Year()
	out["months"] = months
	out["monthDays"] = h.Summarize(h.Month)["dates"]
	anniversaries := map[string][]string{}
	for _, m := range dailymodel.HistoryCatalog {
		for d, v := range h.Data[m.Key] {
			if d[5:] == h.Date[5:] && d < h.Date {
				anniversaries[d] = append(anniversaries[d], strings.TrimSpace(m.Label+" · "+dailymodel.LifeNum(v)+" "+m.Unit))
			}
		}
	}
	dates := []string{}
	for d := range anniversaries {
		dates = append(dates, d)
	}
	slices.Sort(dates)
	slices.Reverse(dates)
	on := []platform.Fields{}
	for _, d := range dates {
		on = append(on, platform.Fields{"day": d, "title": d, "detail": strings.Join(anniversaries[d], " · ")})
	}
	out["onThisDay"] = on
	return p
}

func (h *lifeHistory) Health(a, daily platform.AppRequest, p *dailymodel.LifePanel, full bool) error {
	walk := dailymodel.LifeMeasure{}
	loc := h.day.Location()
	entries := map[string][]healthmodel.HealthRow{}
	err := dailymodel.LifeHistoryItems(a, []string{"entry"}, func(x platform.AppItem) error {
		var v healthmodel.HealthEntry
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
				d := dailymodel.LifeKey(cursor)
				if full || h.includes(d) {
					entries[d] = append(entries[d], healthmodel.HealthRow{ID: x.ID, Version: x.Version, Changed: x.Changed, Entry: v})
				}
				cursor = cursor.AddDate(0, 0, 1)
			}
		}
		switch v.Type {
		case "sleep":
			at = v.End.Add(-time.Millisecond)
		case "meal":
			h.At("meals", at, 1)
		case "workout":
			h.At("workouts", at, 1)
			if strings.Contains(strings.ToLower(v.Name), "walk") {
				d := dailymodel.LifeKey(at.In(loc))
				walk[d] += v.Distance
				if _, exists := entries[d]; !exists {
					entries[d] = nil
				}
			}
		default:
			return nil
		}
		if dailymodel.LifeKey(at.In(loc)) != h.Date {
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
		p.Row(title, time.UnixMilli(start).In(loc).Format("15:04")+" · "+detail, platform.Fields{"at": start, "end": v.End.UnixMilli(), "app": "health", "kind": v.Type, "id": x.ID})
		return nil
	})
	if err != nil {
		return err
	}

	sensors := map[string][]DailyRecord{}
	sensorKinds := []string{"measurement", "activity"}
	if !full {
		sensorKinds = append(sensorKinds, "sleep")
	}
	err = dailymodel.LifeHistoryItems(daily, sensorKinds, func(x platform.AppItem) error {
		var v DailyRecord
		if e := json.Unmarshal(x.Data, &v); e != nil {
			return e
		}
		if v.Kind == "measurement" && v.Category != "steps" {
			return nil
		}
		start := time.UnixMilli(v.Start).In(loc)
		cursor := time.Date(start.Year(), start.Month(), start.Day(), 0, 0, 0, 0, loc)
		for count := 0; count < 367 && (count == 0 || cursor.UnixMilli() < v.End); count++ {
			d := dailymodel.LifeKey(cursor)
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
		v := DailyReport(date, 1, sensors[d], group, nil, dailymodel.FocusState{}, nil, nil)["days"].([]dailymodel.DailyDay)[0].Values
		if !full && d == h.Date {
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
				p.Row(dailymodel.LifeNum(v["sleep"])+" h asleep", "Recorded sleep", platform.Fields{"app": "health", "kind": "sleep", "at": date.AddDate(0, 0, 1).UnixMilli()})
			}
			for _, sample := range sensors[d] {
				if sample.Kind == "activity" && sample.Source == "Health Connect" && dailymodel.LifeKey(time.UnixMilli(sample.Start).In(loc)) == h.Date {
					p.Row(sample.Title, time.UnixMilli(sample.Start).In(loc).Format("15:04")+" · Health Connect", platform.Fields{"app": "health", "kind": "workout", "at": sample.Start, "end": sample.End})
				}
			}
		}
		km := max(v["Walking km"], walk[d])
		if km == 0 && v["steps"] > 0 {
			km = v["steps"] * 0.00072
			h.Estimated = true
		}
		if km > 0 {
			if full {
				if h.Data["walking"] == nil {
					h.Data["walking"] = dailymodel.LifeMeasure{}
				}
				h.Data["walking"][d] = km
			} else {
				h.Tally("walking", d, km)
			}
		}
		for _, sample := range sensors[d] {
			if sample.Kind == "activity" && sample.Source == "Health Connect" && dailymodel.LifeKey(time.UnixMilli(sample.Start).In(loc)) == d {
				h.Tally("workouts", d, 1)
			}
		}
		h.Tally("steps", d, v["steps"])
		h.Tally("sleep", d, v["sleep"])
		if d == h.Date && v["steps"] > 0 {
			p.Row(dailymodel.LifeNum(v["steps"])+" steps", "Recorded daily total", platform.Fields{"app": "health", "kind": "steps", "at": date.AddDate(0, 0, 1).UnixMilli()})
		}
	}
	return nil
}

// A gap describes absence of visible events only. Never infer sleep, absence
// or a specific missing source. Daily totals have no real timestamp.
func (h *lifeHistory) Timeline(p *dailymodel.LifePanel, out platform.Fields, now time.Time) {
	start, stop := h.day.UnixMilli(), h.day.AddDate(0, 0, 1).UnixMilli()
	slices.SortStableFunc(p.Rows, func(a, b platform.Fields) int { return cmp.Compare(a["at"].(int64), b["at"].(int64)) })
	gaps := []platform.Fields{}
	cursor := start
	gap := func(t int64) {
		if t-cursor >= 90*60000 {
			gaps = append(gaps, platform.Fields{"start": cursor, "end": t})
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

// Aggregate on the server in the member's local time. Load titles once, and
// only for recordings played on the requested date. Repeated plays with a
// break are separate events; consecutive playback heartbeats are one session.
func (h *lifeHistory) Listens(a platform.AppRequest, history *dailymodel.LifePanel) error {
	settings, err := musicmodel.MusicOptionsOf(a)
	if err != nil || !settings.History {
		return err
	}
	loc := h.day.Location()
	base := " FROM music_listens t JOIN lifeos_item i ON i.id=t.item AND i.app='music' JOIN members m ON m.id=i.owner AND m.active WHERE t.member=$1 AND (i.owner=$1 OR i.audience='household') AND i.kind IN ('track','episode')"
	rows, err := a.Tx.QueryContext(a.Ctx, "SELECT to_char(t.at_time AT TIME ZONE $2,'YYYY-MM-DD') AS day,sum(t.seconds),coalesce(sum(t.seconds) FILTER (WHERE i.kind='episode'),0)"+base+" GROUP BY 1", a.ID, loc.String())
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
		h.Tally("music", d, n/60)
		h.Tally("podcast", d, podcasts/60)
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return err
	}
	rows, err = a.Tx.QueryContext(a.Ctx, "SELECT t.item,t.at_time,t.seconds"+base+" AND t.at_time>=$2 AND t.at_time<$3 ORDER BY t.at_time,t.item", a.ID, h.day, h.day.AddDate(0, 0, 1))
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
	rows, err = a.Tx.QueryContext(a.Ctx, platform.AppItemQuery+" AND i.id=ANY($3::text[]) AND i.kind IN ('track','episode') AND (i.owner=$2 OR i.audience='household')", a.App, a.ID, ids)
	if err != nil {
		return err
	}
	defer rows.Close()
	titles := map[string]string{}
	kinds := map[string]string{}
	for rows.Next() {
		x, e := a.ReadItem(rows)
		if e != nil {
			return e
		}
		var tag musicmodel.MusicTags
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
			history.Row(title, time.UnixMilli(v.at).In(loc).Format("15:04")+" · "+dailymodel.LifeNum(v.seconds/60)+" min", platform.Fields{"app": "music", "kind": kinds[v.item], "id": v.item, "at": v.at, "end": v.last})
		}
	}
	return nil
}
