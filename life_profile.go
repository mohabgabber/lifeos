package main

import (
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"
)

func lifeReview(l lifeLog, days []healthDay, today, tab string) []*lifePanel {
	if tab == "lab" {
		p := panel("Personal experiments", "Compare days on either side of a threshold. Try a week or two. Missing data and incomplete days are excluded. Cross-app measures require sharing in the coach settings.")
		q := l.Experiment
		if q.Start != "" {
			_, _, yes, no := lifeQuestInfo(q, days, today)
			start, _ := time.Parse(time.DateOnly, q.Start)
			todayDate, _ := time.Parse(time.DateOnly, today)
			span := min(q.Days, int(todayDate.Sub(start).Hours()/24)+1)
			title := q.Question
			if title == "" {
				title = "Does " + q.Metric + " relate to " + q.Outcome + "?"
			}
			p.row(title, fmt.Sprintf("%s · %d / %d days · through %s", lifeTarget(q.Metric, q.Threshold), span, q.Days, lifeShift(q.Start, q.Days-1)), lifeBar(float64(span), float64(q.Days)))
			for i, series := range [][]float64{yes, no} {
				text := "No comparable days yet"
				if len(series) > 0 {
					text = fmt.Sprintf("Mean %s · %s%s across %d days", q.Outcome, lifeNum(dailyMean(series)), lifeUnit(q.Outcome), len(series))
				}
				p.row([]string{"Threshold met", "Other recorded days"}[i], text, fields{"bars": series})
			}
			if len(yes) >= 3 && len(no) >= 3 {
				delta := dailyMean(yes) - dailyMean(no)
				p.row("Observed difference · association only", fmt.Sprintf("%+.1f%s in %s on days meeting your threshold. Workload, weekends and changes in sleep can also influence this. Repeat under similar conditions before drawing conclusions.", delta, lifeUnit(q.Outcome), q.Outcome))
			} else {
				p.row("Too few comparable days", "Aim for at least three days in each group before comparing averages. Do not change safe habits to create a comparison.")
			}
			p.row("End this experiment", "Keep your source records", lifeAction("experiment", ""))
		}
		p.row("Design an experiment", "Choose a question, measures and duration. A new experiment replaces the current comparison.", lifeAction("design", ""))
		return []*lifePanel{p}
	}
	p := panel("Seven days in review", lifeShift(today, -6)+" – "+today+" · compared with the previous seven days")
	best := panel("Personal records", "Best recorded day in the past six weeks. Blank bars indicate missing data.")
	xp := 0
	bars := []float64{}
	for i := 6; i >= 0; i-- {
		s := l.Days[lifeShift(today, -i)]
		xp += s.xp()
		bars = append(bars, float64(s.xp()))
	}
	p.row(fmt.Sprintf("%d XP", xp), "Your progress · oldest to newest", fields{"bars": bars})
	for _, key := range []string{"Walking km", "steps", "exercise", "focus", "completed", "screen", "sleep", "water", "meditation", "mood", "work", "protein"} {
		sum, n, v := lifeStats(days, key, lifeShift(today, -6), today)
		old, m, _ := lifeStats(days, key, lifeShift(today, -13), lifeShift(today, -7))
		unit := lifeUnit(key)
		if n > 0 {
			label := fmt.Sprintf("%d of 7 days · no earlier comparison", n)
			if m > 0 {
				label = fmt.Sprintf("%d of 7 days · %+.1f%s per observed day", n, sum/float64(n)-old/float64(m), unit)
			}
			amount := lifeNum(sum) + unit
			if key == "sleep" || key == "mood" || key == "water" || key == "protein" {
				amount = lifeNum(sum/float64(n)) + unit + " avg"
			}
			p.row(key+" · "+amount, label, fields{"bars": v})
		}
		if !slices.Contains([]string{"Walking km", "steps", "completed", "focus"}, key) {
			continue
		}
		_, n, series := lifeStats(days, key, lifeShift(today, -41), today)
		if n > 0 {
			record := slices.Max(series)
			date := days[slices.Index(series, record)].Day
			best.row(key+" · "+lifeNum(record)+unit, date, fields{"bars": series, "record": date == today})
		}
	}
	if len(best.Rows) == 0 {
		best.row("No records yet", "Add an activity to begin.")
	}
	if !l.Reviews[lifeWeek(today)] {
		p.row("Finish weekly review", "One completion per week", lifeAction("review", ""))
	} else {
		p.row("Week reviewed", "See you next week")
	}
	return []*lifePanel{p, best}
}

// Cross-app profile queries are read-only. Do not acquire another app's
// personal-row lock while the caller's progress row is locked.
func lifePrivate(a appRequest, kind string, visit func(appItem) error) error {
	rows, e := a.tx.QueryContext(a.ctx, appItemQuery+" AND i.owner=$2 AND i.kind=$3 AND i.audience='private' ORDER BY i.changed DESC LIMIT 500", a.App, a.ID, kind)
	if e != nil {
		return e
	}
	defer rows.Close()
	for rows.Next() {
		x, e := a.readItem(rows)
		if e != nil {
			return e
		}
		if e = visit(x); e != nil {
			return e
		}
	}
	return rows.Err()
}
func (s *server) lifeProfile(a appRequest, l lifeLog, today string, out fields) error {
	p := panel("Your LifeOS profile", "Private to you. Protected apps and other members’ data are excluded.")
	badges := panel("Badge collection", "Choose an earned badge for this profile. Keep playing to discover hidden badges.")
	total := 0
	selected := ""
	best := 0
	records := panel("Records", "Four weeks of progress in available apps")
	badge := func(name, tier, description string, at, goal int) {
		text := fmt.Sprintf("%s · %s · %d/%d", tier, description, min(at, goal), goal)
		if at >= goal {
			if l.Pin == name {
				selected = name
				name = "★ " + name
			}
			badges.row(name, text, lifeAction("pin", strings.TrimPrefix(name, "★ ")), fields{"tier": tier})
		} else {
			badges.row(name, text, lifeBar(float64(at), float64(goal)), fields{"tier": tier})
		}
	}
	for _, app := range []string{"daily", "health", "learning", "hobbies", "projects"} {
		b, ok, e := s.wellbeingSource(a, app, a.App != app)
		if e != nil {
			return e
		}
		if !ok {
			continue
		}
		values := map[string]int{}
		label := map[string]string{"daily": "Daily", "health": "Health", "hobbies": "Games", "learning": "Academy", "projects": "Projects"}[app]
		n := 0
		switch app {
		case "health", "daily":
			current := l
			if app != a.App {
				current = lifeLog{}
				e = lifePrivate(b, "life-progress", func(x appItem) error { return json.Unmarshal(x.Data, &current) })
				if e != nil {
					return e
				}
			}
			count, _, _, _, km, _ := lifeSummary(current, today)
			n = count
			sessions, workouts, evening, morning := 0, 0, 0, 0
			var dates []string
			for key, d := range current.Days {
				values[key] = d.xp()
				sessions += d.Sessions
				if d.Morning {
					morning++
				}
				if d.Skills[1] > 0 {
					workouts++
				}
				if d.Skills[4] == 30 {
					evening++
				}
				if d.xp() > 0 {
					dates = append(dates, key)
				}
			}
			if app == "daily" {
				badge("Early Bird", "Rare", "Morning routines", morning, 10)
				badge("Deep Thinker", "Epic", "Focus sessions", sessions, 100)
			} else {
				badge("Explorer", "Rare", "Walking km including estimates", int(km), 100)
				badge("Iron Discipline", "Epic", "Workout days", workouts, 50)
				badge("Night Ritual", "Common", "Evening routines", evening, 7)
			}
			slices.Sort(dates)
			for i := 1; i < len(dates); i++ {
				if dates[i] > lifeShift(dates[i-1], 7) {
					best++
					break
				}
			}
		case "learning":
			var j academyJourney
			e = lifePrivate(b, "academy-journey", func(x appItem) error { return json.Unmarshal(x.Data, &j) })
			n = j.XP
			values = j.Days
			badge("Scholar", "Legendary", "Lessons completed", j.Total["lesson"], 100)
			records.row("Cards reviewed", fmt.Sprintf("%d recorded reviews", j.Total["review"]))
		case "hobbies":
			var c careerStats
			e = lifePrivate(b, "career", func(x appItem) error { return json.Unmarshal(x.Data, &c) })
			n = c.XP
			values = c.Day
		case "projects":
			e = lifeProjectHistory(b, func(_ appItem, task projectTask) error {
				d := task.Completed[:10]
				if d <= today && values[d] < 100 {
					n += 10
					values[d] += 10
				}
				return nil
			})
		}
		if e != nil {
			return e
		}
		series := []float64{}
		for i := 27; i >= 0; i-- {
			key := lifeShift(today, -i)
			if v, ok := values[key]; ok {
				series = append(series, float64(v))
			} else {
				series = append(series, -1)
			}
		}
		records.row(label+" · "+fmt.Sprint(n)+" XP", "Last 28 days", fields{"bars": series, "app": app})
		total += n
	}
	if best > 0 {
		badge("Fresh Start", "Rare", "Returned after a break", 1, 1)
	}
	p.row(fmt.Sprintf("Level %d · %d XP", total/500+1, total), fmt.Sprintf("%d XP to the next level", 500-total%500), lifeBar(float64(total%500), 500))
	if selected != "" {
		p.row("★ "+selected, "Remove featured badge", lifeAction("pin", ""))
	}
	out["panels"] = []*lifePanel{p, badges, records}
	return nil
}

func lifeDistance(points []routePoint) float64 {
	const rad = math.Pi / 180
	sum := 0.
	for i := 1; i < len(points); i++ {
		p, q := points[i-1], points[i]
		if q.At <= p.At || q.At-p.At > 30*60000 || p.Accuracy > 150 || q.Accuracy > 150 {
			continue
		}
		lat, lon := (p.Lat-q.Lat)*rad/2, (p.Lon-q.Lon)*rad/2
		km := 12742 * math.Asin(math.Min(1, math.Sqrt(math.Sin(lat)*math.Sin(lat)+math.Cos(p.Lat*rad)*math.Cos(q.Lat*rad)*math.Sin(lon)*math.Sin(lon))))
		if km*3600000/float64(q.At-p.At) < 350 {
			sum += km
		}
	}
	return sum
}
