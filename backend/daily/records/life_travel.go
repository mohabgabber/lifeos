package records

import (
	"cmp"
	"fmt"
	dailymodel "lifeos/backend/daily/model"
	"lifeos/backend/internal/platform"
	"math"
	"slices"
	"strings"
	"time"
)

func (h *lifeHistory) Routes(a platform.AppRequest, l dailymodel.LifeLog, tab string, history *dailymodel.LifePanel, visits map[string]int, labels map[string]string, out platform.Fields) error {
	full := tab == "map"
	trips := []platform.Fields{}
	km := 0.
	gaps, minutes := 0, 0
	longest, first, last := "", "", ""
	peak := 0.
	if !slices.Contains(l.Hidden, "routes") {
		start := time.Date(h.day.Year(), 1, 1, 0, 0, 0, 0, h.day.Location())
		end := start.AddDate(1, 0, 0)
		if h.StoryStart != "" {
			start, _ = time.ParseInLocation(time.DateOnly, h.StoryStart, h.day.Location())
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
			args = append(args, start.UnixMilli()/dailymodel.RouteDay, (end.UnixMilli()-1)/dailymodel.RouteDay)
		}
		rows, e := a.Tx.QueryContext(a.Ctx, query+" ORDER BY day", args...)
		if e != nil {
			return e
		}
		defer rows.Close()
		// UTC buckets usually span two local dates. Merge before measuring.
		d := ""
		points := []dailymodel.RoutePoint{}
		flush := func() {
			if len(points) == 0 {
				return
			}
			distance := dailymodel.LifeDistance(points)
			covered, missing := dailymodel.LifeTravelStats(points)
			h.Tally("travel", d, distance)
			h.Tally("routes", d, 1)
			if d == h.Date {
				out["points"] = dailymodel.LifeSample(points, 1440)
				history.Row("Route · "+dailymodel.LifeNum(distance)+" km", fmt.Sprintf("%d readings · %d min covered · %d gaps", len(points), covered, missing), platform.Fields{"source": "routes", "app": "daily", "kind": "route", "at": points[0].At, "archive": d})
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
			trips = append(trips, platform.Fields{"day": d, "km": math.Round(distance*100) / 100, "minutes": covered, "gaps": missing, "place": name, "country": m.Country, "points": dailymodel.LifeSample(points, 32), "readings": len(points), "first": points[0].At, "last": points[len(points)-1].At})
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
			batch, err := dailymodel.DecodeRouteDay(a.ID, utcDay, payload)
			if err != nil {
				return err
			}
			for _, point := range batch {
				if !full && (point.At < start.UnixMilli() || point.At >= end.UnixMilli()) {
					continue
				}
				date := dailymodel.LifeKey(time.UnixMilli(point.At).In(h.day.Location()))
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
	atlas := dailymodel.Panel("Places over time", fmt.Sprintf("%d countries · %d named places · %d days with routes", len(countries), len(places), len(trips)))
	for _, key := range dates {
		v := l.Memories[key]
		atlas.Row(key+" · "+strings.TrimSpace(v.Place+" "+v.Country), v.Text, dailymodel.LifeAction("date", key))
	}
	if len(atlas.Rows) == 0 {
		atlas.Row("Save your first place", "Attach a city and country to this date.")
	}
	frequent := dailymodel.Panel("Time at named places", "Based on recorded visits. Location labels stay inside LifeOS.")
	names := []string{}
	for k := range visits {
		names = append(names, k)
	}
	slices.SortFunc(names, func(x, y string) int { return cmp.Or(cmp.Compare(visits[y], visits[x]), cmp.Compare(x, y)) })
	for _, k := range names[:min(20, len(names))] {
		frequent.Row(k, fmt.Sprintf("%d h %d min", visits[k]/60, visits[k]%60))
	}
	highlights := dailymodel.Panel("Location milestones", "Travel is estimated. Gaps over 30 minutes and low-accuracy readings are excluded.")
	if first != "" {
		highlights.Row("First recorded trip", first, dailymodel.LifeAction("date", first))
		if longest != "" {
			highlights.Row("Longest recorded day", dailymodel.LifeNum(peak)+" km · "+longest, dailymodel.LifeAction("date", longest))
		}
		highlights.Row("Latest route", last, dailymodel.LifeAction("date", last))
	}
	out["panels"] = []*dailymodel.LifePanel{atlas, frequent, highlights}
	out["trips"] = trips
	out["travel"] = platform.Fields{"km": math.Round(km*100) / 100, "days": len(trips), "countries": len(countries), "places": len(places), "gaps": gaps, "minutes": minutes}
	return nil
}
