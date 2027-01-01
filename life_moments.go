package main

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"slices"
	"time"
)

// A day, month and year share one visibility policy. Resolve protected sources
// on every read, including old dates, without saving a cross-app activity log.
func (s *server) lifeMoments(a appRequest, r *http.Request, day time.Time, l lifeLog, in lifeInput, out fields) error {
	h := newLifeHistory(day, out["today"].(string))
	if in.Value == "story" && in.Tab == "wrapped" && in.Action == "" {
		if in.Days < 1 || in.Days > 365 {
			return bad("Choose a story from 1 to 365 days")
		}
		h.storyStart = lifeKey(day.AddDate(0, 0, 1-in.Days))
	}
	date, loc := h.date, day.Location()
	end := day.AddDate(0, 0, 1)
	visible := func(app string) bool { return !slices.Contains(l.Hidden, app) }
	can := func(app string) (appRequest, bool, error) {
		if !visible(app) {
			return appRequest{}, false, nil
		}
		return s.wellbeingSource(a, app, true)
	}
	sources := panel("Included sources", "Only available, unprotected sources can appear. Hidden libraries always stay private.")
	for _, app := range lifeSources {
		label := map[string]string{"daily": "Schedule and focus", "health": "Health and mood", "learning": "Academy", "hobbies": "Games", "finance": "Expenses", "music": "Music", "cinema": "Cinema", "projects": "Projects", "routes": "Route history"}[app]
		sources.row(label, map[bool]string{true: "Included when available", false: "Hidden"}[visible(app)], lifeAction("hide", app), fields{"key": app, "included": visible(app)})
	}
	out["sources"] = sources.Rows
	out["memory"] = l.Memories[date]
	if l.Memories[date].Attached || (in.Action == "memory" && in.RemoveAttachment) {
		photo, err := momentAttachment(a, in)
		if err != nil {
			return err
		}
		if photo != "" {
			out["photoData"] = photo
		}
	}
	history := panel("Your day", "Local time. A gap means no available events were recorded, not necessarily inactivity.")
	add := func(at time.Time, title, text, app, kind, id string, until int64) {
		if at.Before(day) || !at.Before(end) {
			return
		}
		history.row(title, at.In(loc).Format("15:04")+" · "+text, fields{"at": at.UnixMilli(), "app": app, "id": id, "kind": kind, "end": until})
	}
	visits := map[string]int{}
	labels := map[string]string{}
	if visible("routes") {
		maxTime := map[string]int{}
		if err := lifeHistoryItems(a, []string{"place"}, func(x appItem) error {
			var v dailyRecord
			if e := json.Unmarshal(x.Data, &v); e != nil {
				return e
			}
			if v.End <= v.Start {
				return nil
			}
			at := time.UnixMilli(v.Start).In(loc)
			d := lifeKey(at)
			mins := int((v.End - v.Start) / 60000)
			visits[v.Title] += mins
			if mins > maxTime[d] {
				labels[d] = v.Title
				maxTime[d] = mins
			}
			if d == date {
				history.row(v.Title, at.Format("15:04")+" · "+fmt.Sprint(mins)+" min at this place", fields{"at": v.Start, "end": v.End, "app": "daily", "source": "routes", "kind": "place", "id": x.ID})
			}
			return nil
		}); err != nil {
			return err
		}
	}
	if e := h.routes(a, l, in.Tab, history, visits, labels, out); e != nil {
		return e
	}
	if in.Tab == "map" {
		if b, ok, e := can("health"); e != nil {
			return e
		} else if ok && visible("routes") {
			if e = h.health(b, a, panel("", ""), true); e != nil {
				return e
			}
			travel := out["travel"].(fields)
			total := 0.
			for d, v := range h.data["walking"] {
				if d <= h.today {
					total += v
				}
			}
			travel["walkingKm"] = math.Round(total*100) / 100
			travel["walkingEstimated"] = h.estimated
			for _, trip := range out["trips"].([]fields) {
				if v := h.data["walking"][trip["day"].(string)]; v > 0 {
					trip["walkingKm"] = math.Round(v*100) / 100
				}
			}
		}
		return nil
	}
	memories := panel("On this day", "Revisit saved moments and recorded milestones.")
	dates := []string{}
	for d := range l.Memories {
		dates = append(dates, d)
		h.tally("memories", d, 1)
	}
	slices.Sort(dates)
	slices.Reverse(dates)
	monthly := []fields{}
	for _, d := range dates {
		m := l.Memories[d]
		if d[:7] == h.month {
			monthly = append(monthly, fields{"day": d, "title": m.Place, "detail": m.Text, "country": m.Country, "photo": m.Photo})
		}
		if d != date && (d[5:] == date[5:] || d[:7] == h.month) && len(memories.Rows) < 16 {
			memories.row(d+" · "+m.Place, m.Text, lifeAction("date", d))
		}
	}
	out["monthMemories"] = monthly
	links := map[string]lifeStudyLink{}
	if b, ok, e := can("learning"); e != nil {
		return e
	} else if ok {
		if e = lifeStudyMoments(b, h, history, links); e != nil {
			return e
		}
		if e = lifePrivate(b, "academy-journey", func(x appItem) error {
			var journey academyJourney
			if err := json.Unmarshal(x.Data, &journey); err != nil {
				return err
			}
			for d, value := range journey.Days {
				h.tally("academy", d, float64(value))
			}
			if xp := journey.Days[date]; xp > 0 {
				history.row("Study · "+fmt.Sprint(xp)+" XP", "Daily Academy total", fields{"app": "learning", "kind": "progress", "at": end.UnixMilli()})
			}
			return nil
		}); e != nil {
			return e
		}
	}
	if visible("daily") {
		for d, v := range l.Days {
			h.tally("xp", d, float64(v.xp()))
		}
		if xp := l.Days[date].xp(); xp > 0 {
			history.row(fmt.Sprintf("%d XP earned", xp), "Daily progress", fields{"app": "daily", "kind": "progress", "at": end.UnixMilli()})
		}
	}
	if visible("daily") || len(links) > 0 {
		kinds := []string{"work"}
		if visible("daily") {
			kinds = append(kinds, "task", "appointment", "event", "block", "completion", "shift")
		}
		if err := lifeHistoryItems(a, kinds, func(x appItem) error {
			var v dailyRecord
			if err := json.Unmarshal(x.Data, &v); err != nil {
				return err
			}
			at := time.UnixMilli(v.Start)
			if v.Source == "Academy" {
				// Old study sessions retain only an opaque grouping id and title. If an
				// active library no longer resolves the title uniquely, don't display it.
				link := links[v.Title]
				if ref := v.Options["study-link"]; ref != "" {
					link = links["ref:"+ref]
				}
				if link.id != "" && v.Category != "Reading" {
					k := "study"
					h.at(k, at, v.Value)
					add(at, link.name, v.Category+" · "+lifeNum(v.Value)+" min", link.app, link.kind, link.id, v.End)
				}
				return nil
			}
			if !visible("daily") {
				return nil
			}
			label := v.Kind
			if v.Done || v.Kind == "completion" {
				label = "Completed"
				h.at("done", at, 1)
			} else if v.Kind != "work" {
				h.at("events", at, 1)
			}
			add(at, v.Title, label, "daily", v.Kind, x.ID, v.End)
			return nil
		}); err != nil {
			return err
		}
	}
	health, hasHealth, e := can("health")
	if e != nil {
		return e
	}
	if hasHealth {
		if e = h.health(health, a, history, false); e != nil {
			return e
		}
	}
	if visible("daily") || hasHealth {
		if b, ok, e := can("mind"); e != nil {
			return e
		} else if ok {
			if visible("daily") {
				t, e := wellbeingFocus(b)
				if e != nil {
					return e
				}
				t.eachTrackedSegment(time.Now().UnixMilli(), func(v timeSegment) {
					code := clockCategory(v)
					focus := v.Mode == "Focus" && !v.Break
					v.clockMinutes(loc, func(d string, n float64) {
						if focus {
							h.tally("focus", d, n)
						}
						if code != "" {
							h.tally(code, d, n)
						}
					})
					start, stop := max(day.UnixMilli(), v.Start), min(end.UnixMilli(), v.End)
					if stop <= start {
						return
					}
					title := v.Activity
					if title == "" {
						title = "Focus"
					}
					add(time.UnixMilli(start), title+" · "+lifeNum(float64(stop-start)/60000)+" min", v.Mode, "daily", "focus", v.Session, stop)
				})
			}
			if hasHealth {
				if e = lifeHistoryItems(b, []string{"Mood"}, func(x appItem) error {
					var m mindRecord
					if err := json.Unmarshal(x.Data, &m); err != nil {
						return err
					}
					h.stamp("mood", m.At, 1)
					add(time.UnixMilli(m.At), fmt.Sprintf("Mood · %d / 5", m.Mood), "Check-in", "health", "mood", x.ID, 0)
					return nil
				}); e != nil {
					return e
				}
			}
		}
	}
	if b, ok, e := can("hobbies"); e != nil {
		return e
	} else if ok {
		if e = lifeHistoryItems(b, []string{"practice"}, func(x appItem) error {
			var list []hobbyAttempt
			if err := json.Unmarshal(x.Data, &list); err != nil {
				return err
			}
			for _, v := range list {
				h.stamp("games", v.At, 1)
				target := v.Drill
				if v.Topic == "Morse" {
					target = v.Topic
				}
				add(time.UnixMilli(v.At), v.Topic, v.Drill, "hobbies", "game", target, 0)
			}
			return nil
		}); e != nil {
			return e
		}
	}
	if b, ok, e := can("projects"); e != nil {
		return e
	} else if ok {
		if e = lifeProjectHistory(b, func(x appItem, v projectTask) error {
			at, e := time.Parse(time.RFC3339, v.Completed)
			if e != nil {
				at, e = time.ParseInLocation(time.DateOnly, v.Completed, loc)
				if e != nil {
					return nil
				}
				at = at.AddDate(0, 0, 1).Add(-time.Millisecond)
			}
			h.at("projects", at, 1)
			if v.Kind == "Milestone" {
				h.at("milestones", at, 1)
			}
			if lifeKey(at.In(loc)) == date {
				history.row(v.Title, v.Kind+" finished", fields{"app": "projects", "at": at.UnixMilli(), "id": x.ID, "taskId": v.ID, "kind": "task", "archive": v.Title})
			}
			return nil
		}); e != nil {
			return e
		}
	}
	if b, ok, e := can("music"); e != nil {
		return e
	} else if ok {
		if e = h.listens(b, history); e != nil {
			return e
		}
	}
	if visible("cinema") {
		c, e := cinemaMember(a.ctx, a.tx, r)
		if e != nil {
			return e
		}
		if !c.protected && !c.Restricted && c.authorize(a.ctx, a.tx, "") == nil {
			rows, e := a.tx.QueryContext(a.ctx, cinemaSelect+" AND o.state='ready' AND o.purpose='video' AND p.details IS NOT NULL", a.ID, false, c.age)
			if e != nil {
				return e
			}
			for rows.Next() {
				x, err := cinemaRead(rows, c)
				if err != nil {
					rows.Close()
					return err
				}
				if x.Progress.PlayedAt != nil {
					h.at("cinema", *x.Progress.PlayedAt, 1)
					add(*x.Progress.PlayedAt, x.Metadata.Title, "Last played · Cinema", "cinema", "video", x.ID, 0)
				}
			}
			rows.Close()
			if e = rows.Err(); e != nil {
				return e
			}
		}
	}
	if visible("finance") {
		if ok, e := lifeFinanceVisible(a); e != nil {
			return e
		} else if ok {
			rows, e := a.tx.QueryContext(a.ctx, "SELECT body->>'date',CASE WHEN body->>'date'=$2 THEN id END FROM entries WHERE owner=$1 AND body->>'kind'='expense' AND ((left(body->>'date',4)=$3 OR right(body->>'date',5)=$4) OR ($5<>'' AND body->>'date' BETWEEN $5 AND $2)) ORDER BY created,id", a.ID, date, h.year, date[5:], h.storyStart)
			if e != nil {
				return e
			}
			n := 0
			for rows.Next() {
				var d string
				var id *string
				if e = rows.Scan(&d, &id); e != nil {
					rows.Close()
					return e
				}
				h.tally("expenses", d, 1)
				if id != nil {
					n++
					history.row(fmt.Sprintf("Expense %d", n), "View privately in Finance", fields{"app": "finance", "kind": "expense", "id": *id, "at": end.UnixMilli()})
				}
			}
			rows.Close()
			if e = rows.Err(); e != nil {
				return e
			}
		}
	}
	if h.storyStart != "" {
		// Return only the story, never the entire archive or a location trail.
		slides := []fields{}
		if in.Days == 1 {
			if m := l.Memories[date]; visible("daily") && (m.Place != "" || m.Text != "") {
				slides = append(slides, fields{"title": m.Place, "detail": m.Text, "source": "daily"})
			}
			for _, row := range history.Rows {
				if row["kind"] == "route" || row["kind"] == "expense" {
					continue
				}
				slides = append(slides, fields{"title": row["title"], "detail": row["text"], "source": row["app"]})
				if len(slides) >= 5 {
					break
				}
			}
		}
		for _, metric := range h.summarize("")["metrics"].([]fields) {
			value := metric["value"].(float64)
			if value <= 0 {
				continue
			}
			title := lifeNum(value)
			if metric["unit"] != "" {
				title += " " + metric["unit"].(string)
			}
			detail := metric["label"].(string)
			if in.Days > 1 {
				n := metric["days"].(int)
				if n > 1 {
					detail += fmt.Sprintf(" · %d recorded days", n)
				}
				if key := metric["key"]; key == "focus" || key == "steps" || key == "reading" || key == "study" || key == "music" {
					if peak, err := time.Parse(time.DateOnly, metric["bestDay"].(string)); err == nil {
						detail += " · Most on " + peak.Format("Mon, Jan 2")
					}
				}
			}
			slides = append(slides, fields{"title": title, "detail": detail, "source": metric["source"]})
		}
		clear(out)
		out["slides"] = slides
		out["from"] = h.storyStart
		out["through"] = date
		return nil
	}
	wrapped := h.write(out)
	for _, row := range out["onThisDay"].([]fields) {
		d := row["day"].(string)
		if v, exists := l.Memories[d]; exists {
			if v.Place != "" {
				row["title"] = v.Place
			}
			if v.Text != "" {
				row["detail"] = v.Text + " · " + row["detail"].(string)
			}
			if v.Photo != "" {
				row["photo"] = v.Photo
			}
		} else {
			memories.row(d, row["detail"].(string), lifeAction("date", d))
		}
	}
	if len(memories.Rows) == 0 {
		memories.row("No earlier records", "Save a memory to see it here next year.")
	}
	h.timeline(history, out, time.Now())
	if len(history.Rows) == 0 {
		history.row("No entries to show", "Try another date, check your source choices or open a protected app directly.")
	}
	if in.Tab == "wrapped" {
		out["panels"] = []*lifePanel{wrapped, sources}
	} else {
		out["panels"] = []*lifePanel{history, memories, wrapped, sources}
	}
	return nil
}
