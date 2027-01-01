package main

import (
	"encoding/json"
	"lifeos/internal/finance"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"time"
)

// Home carries summaries only for sources that may be previewed without a PIN.
// The summary is never persisted to the client or shared with the household.
func (s *server) dayDesk(base appRequest, r *http.Request, financeOK bool) ([]fields, fields) {
	cards := []fields{}
	lights := fields{}
	if base.Restricted {
		return cards, lights
	}
	_, zone := memberLocalTime(base)
	now := time.Now().In(zone)
	today := lifeKey(now)
	morning, evening := now.Hour() < 12, now.Hour() >= 18
	add := func(app, title, detail string) {
		cards = append(cards, fields{"app": app, "title": title, "detail": detail, "key": today + app + title})
	}
	source := func(app string) (appRequest, bool) {
		a, ok, e := s.wellbeingSource(base, app, true)
		return a, ok && e == nil && !a.Restricted
	}
	if a, ok := source("health"); ok {
		read := s.healthPeriod
		if _, free := source("daily"); !free {
			read = healthSnapshot
		}
		if data, e := read(a, healthInput{Day: today, Zone: zone.String(), Days: 2}); e == nil {
			state := data.(fields)
			values := lifeDayValues(state["days"].([]healthDay))[today]
			if morning && values["sleep"] > 0 {
				add("health", "Overnight recovery", lifeNum(values["sleep"])+" h asleep")
			}
			if evening && values["kcal"] > 0 {
				add("health", "Today's nutrition", lifeNum(values["kcal"])+" kcal logged · Review meals")
			}
		}
	}
	if a, ok := source("projects"); ok {
		total, finished := 0, 0
		var next string
		_ = lifePrivate(a, "project", func(x appItem) error {
			var v projectData
			if json.Unmarshal(x.Data, &v) == nil && v.Status == "Active" {
				for _, task := range v.Tasks {
					if task.Due == today || task.Start == today {
						total++
						if task.Stage == "Done" {
							finished++
						} else if next == "" {
							next = task.Title
						}
					}
				}
			}
			return nil
		})
		if total > 0 {
			lights["projects"] = float64(finished) / float64(total)
			title := fmt.Sprintf("%d of %d tasks done", finished, total)
			if next == "" {
				next = "Today’s priorities complete"
			}
			add("projects", title, next)
		}
	}
	if a, ok := source("learning"); ok {
		n := 0
		_ = lifePrivate(a, "study-link", func(x appItem) error {
			var c studyLink
			if json.Unmarshal(x.Data, &c) == nil && c.Due <= now.UnixMilli() {
				n++
			}
			return nil
		})
		// Replay only review logs for current courses, never decode whole textbooks on Home.
		decks := map[string][]reviewEvent{}
		rows, e := a.tx.QueryContext(a.ctx, appItemQuery+" AND i.owner=$2 AND i.kind='reviews' AND EXISTS(SELECT 1 FROM lifeos_item c WHERE c.app=i.app AND c.id=i.parent AND c.owner=$2 AND c.kind='course' AND c.audience='private') ORDER BY i.created,i.id", a.App, a.ID)
		if e == nil {
			for rows.Next() {
				x, e := a.readItem(rows)
				if e != nil {
					break
				}
				var batch []reviewEvent
				if json.Unmarshal(x.Data, &batch) == nil {
					decks[x.Parent] = append(decks[x.Parent], batch...)
				}
			}
			rows.Close()
		}
		for _, events := range decks {
			if d, e := replayReviews(events); e == nil {
				for _, c := range d.Cards {
					if !c.Suspended && c.Due <= today {
						n++
					}
				}
			}
		}
		if n > 0 {
			lights["learning"] = true
			add("learning", "Review in Academy", fmt.Sprintf("%d cards due", n))
		}
	}
	if morning && financeOK {
		rows, e := base.tx.QueryContext(base.ctx, "SELECT body FROM entries WHERE body->>'kind'='recurring' AND owner=$1", base.ID)
		if e == nil {
			var rec []finance.Record
			for rows.Next() {
				var raw []byte
				var item finance.Record
				if rows.Scan(&raw) == nil && json.Unmarshal(raw, &item) == nil {
					rec = append(rec, item)
				}
			}
			rows.Close()
			if n := len(finance.Reminders(rec, base.ID, "personal", now)); n > 0 {
				add("finance", "Upcoming payments", fmt.Sprintf("%d scheduled reminders", n))
			}
		}
	}
	if a, ok := source("forecasts"); ok {
		if item, e := a.personal("weather-city", "settings"); e == nil && item.Version > 0 {
			var cached struct {
				At   int64
				Data struct {
					Condition string
					Temp      float64
					Place     string
				}
			}
			if json.Unmarshal(item.Data, &cached) == nil && now.Unix()-cached.At < 3600 {
				lights["forecasts"] = cached.Data.Condition
				if morning {
					add("forecasts", cached.Data.Place, fmt.Sprintf("%.0f°C · %s", cached.Data.Temp, cached.Data.Condition))
				}
			}
		}
	}
	if a, ok := source("markets"); ok && financeOK {
		if result, e := discover(a.tx, r, a.ID, "EGP", true); e == nil {
			var max float64
			symbol := ""
			for _, q := range result.(map[string]any)["items"].([]listing) {
				if v, e := strconv.ParseFloat(q.Change, 64); e == nil && math.Abs(v) > math.Abs(max) {
					max = v
					symbol = q.Ticker
				}
			}
			if symbol != "" {
				lights["markets"] = max
				if !morning && !evening {
					add("markets", symbol+fmt.Sprintf(" %+.2f%%", max), "Largest watchlist move · last quote")
				}
			}
		}
	}
	if a, ok := source("shield"); ok {
		var ids []string
		if rows, e := a.tx.QueryContext(a.ctx, "SELECT id FROM shield_peer WHERE owner=$1 AND NOT mesh_only", a.ID); e == nil {
			for rows.Next() {
				var id string
				if rows.Scan(&id) == nil {
					ids = append(ids, id)
				}
			}
			rows.Close()
		}
		report := shieldReport()
		if report.Ready(now) {
			for _, id := range ids {
				if t, ok := report.Traffic[id]; ok && now.Unix()-t.Handshake <= 180 {
					lights["shield"] = true
				}
			}
		}
	}
	if a, ok := source("daily"); ok {
		_, records, e := wellbeingCalendar(a, scheduleKinds, true)
		if e == nil {
			if evening {
				n := 0
				for _, v := range records {
					if _, _, yes := dailyOccurs(v, now.AddDate(0, 0, 1)); yes && !v.Done {
						n++
					}
				}
				add("daily", "Plan tomorrow", fmt.Sprintf("%d scheduled items", n))
			} else if !morning {
				if minutes, _ := lifeFree(now, records); minutes >= 10 {
					add("daily", fmt.Sprintf("%d minutes free", minutes), "Start a focus session")
				}
			}
		}
	}

	return cards, lights
}
