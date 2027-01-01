package main

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"
)

// Keep the raw trail inside this request. When zoomed out only retain a small
// polyline for each local day; opening a day returns higher-resolution points.
func lifeSample(points []routePoint, n int) []routePoint {
	if len(points) <= n {
		return points
	}
	small := make([]routePoint, n)
	for i := range small {
		small[i] = points[i*(len(points)-1)/(n-1)]
	}
	return small
}
func lifeTravelStats(points []routePoint) (minutes, gaps int) {
	var duration int64
	for i := 1; i < len(points); i++ {
		p, q := points[i-1], points[i]
		dt := q.At - p.At
		if dt <= 0 {
			continue
		}
		if dt > 30*60000 || q.Accuracy > 150 || p.Accuracy > 150 {
			gaps++
			continue
		}
		duration += dt
	}
	return int(duration / 60000), gaps
}
func (h *lifeHistory) routes(a appRequest, l lifeLog, tab string, history *lifePanel, visits map[string]int, labels map[string]string, out fields) error {
	full := tab == "map"
	trips := []fields{}
	km := 0.
	gaps, minutes := 0, 0
	longest, first, last := "", "", ""
	peak := 0.
	if !slices.Contains(l.Hidden, "routes") {
		start := time.Date(h.day.Year(), 1, 1, 0, 0, 0, 0, h.day.Location())
		end := start.AddDate(1, 0, 0)
		if h.storyStart != "" {
			start, _ = time.ParseInLocation(time.DateOnly, h.storyStart, h.day.Location())
			end = h.day.AddDate(0, 0, 1)
		}
		if tab == "moments" {
			start = h.day
			end = start.AddDate(0, 0, 1)
		}
		query := "SELECT day,payload FROM lifeos_route_day WHERE member=$1"
		args := []any{a.ID}
		if !full {
			query += " AND day BETWEEN $2 AND $3"
			args = append(args, start.UnixMilli()/routeDay, (end.UnixMilli()-1)/routeDay)
		}
		rows, e := a.tx.QueryContext(a.ctx, query+" ORDER BY day", args...)
		if e != nil {
			return e
		}
		defer rows.Close()
		// UTC buckets usually span two local dates. Merge before measuring.
		d := ""
		points := []routePoint{}
		flush := func() {
			if len(points) == 0 {
				return
			}
			distance := lifeDistance(points)
			covered, missing := lifeTravelStats(points)
			h.tally("travel", d, distance)
			h.tally("routes", d, 1)
			if d == h.date {
				out["points"] = lifeSample(points, 1440)
				history.row("Route · "+lifeNum(distance)+" km", fmt.Sprintf("%d readings · %d min covered · %d gaps", len(points), covered, missing), fields{"source": "routes", "app": "daily", "kind": "route", "at": points[0].At, "archive": d})
				out["routeGaps"] = missing
			}
			if !full {
				return
			}
			m := l.Memories[d]
			name := m.Place
			if name == "" {
				name = labels[d]
			}
			trips = append(trips, fields{"day": d, "km": math.Round(distance*100) / 100, "minutes": covered, "gaps": missing, "place": name, "country": m.Country, "points": lifeSample(points, 32), "readings": len(points), "first": points[0].At, "last": points[len(points)-1].At})
			if first == "" {
				first = d
			}
			last = d
			if distance > peak {
				peak = distance
				longest = d
			}
			km += distance
			gaps += missing
			minutes += covered
		}
		for rows.Next() {
			var utcDay int64
			var payload []byte
			if e = rows.Scan(&utcDay, &payload); e != nil {
				return e
			}
			batch, err := decodeRouteDay(a.ID, utcDay, payload)
			if err != nil {
				return err
			}
			for _, point := range batch {
				if !full && (point.At < start.UnixMilli() || point.At >= end.UnixMilli()) {
					continue
				}
				date := lifeKey(time.UnixMilli(point.At).In(h.day.Location()))
				if d != date {
					flush()
					points = nil
					d = date
				}
				points = append(points, point)
			}
		}
		if e = rows.Err(); e != nil {
			return e
		}
		flush()
	}
	if !full {
		return nil
	}
	countries, places := map[string]bool{}, map[string]bool{}
	dates := []string{}
	for date, m := range l.Memories {
		if p := strings.TrimSpace(m.Place); p != "" {
			places[strings.ToLower(p)] = true
		}
		if p := strings.TrimSpace(m.Country); p != "" {
			countries[strings.ToLower(p)] = true
		}
		if m.Place != "" || m.Country != "" {
			dates = append(dates, date)
		}
	}
	for k := range visits {
		if k != "" {
			places[strings.ToLower(strings.TrimSpace(k))] = true
		}
	}
	slices.Sort(dates)
	slices.Reverse(dates)
	slices.Reverse(trips)
	atlas := panel("Places over time", fmt.Sprintf("%d countries · %d named places · %d days with routes", len(countries), len(places), len(trips)))
	for _, key := range dates {
		v := l.Memories[key]
		atlas.row(key+" · "+strings.TrimSpace(v.Place+" "+v.Country), v.Text, lifeAction("date", key))
	}
	if len(atlas.Rows) == 0 {
		atlas.row("Save your first place", "Attach a city and country to this date.")
	}
	frequent := panel("Time at named places", "Based on recorded visits. Location labels stay inside LifeOS.")
	names := []string{}
	for k := range visits {
		names = append(names, k)
	}
	slices.SortFunc(names, func(x, y string) int { return cmp.Or(cmp.Compare(visits[y], visits[x]), cmp.Compare(x, y)) })
	for _, k := range names[:min(20, len(names))] {
		frequent.row(k, fmt.Sprintf("%d h %d min", visits[k]/60, visits[k]%60))
	}
	highlights := panel("Location milestones", "Travel is estimated. Gaps over 30 minutes and low-accuracy readings are excluded.")
	if first != "" {
		highlights.row("First recorded trip", first, lifeAction("date", first))
		if longest != "" {
			highlights.row("Longest recorded day", lifeNum(peak)+" km · "+longest, lifeAction("date", longest))
		}
		highlights.row("Latest route", last, lifeAction("date", last))
	}
	out["panels"] = []*lifePanel{atlas, frequent, highlights}
	out["trips"] = trips
	out["travel"] = fields{"km": math.Round(km*100) / 100, "days": len(trips), "countries": len(countries), "places": len(places), "gaps": gaps, "minutes": minutes}
	return nil
}
