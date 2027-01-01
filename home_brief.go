package main

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"slices"
	"strings"
	"time"
)

type briefPrefs struct {
	Day                 string
	Done, Hidden        map[string]bool
	Priority, Signature string
	StyleKey, Style     string
}
type briefAction struct {
	App            string  `json:"app"`
	ID             string  `json:"id"`
	Kind           string  `json:"kind"`
	Title          string  `json:"title"`
	Reason         string  `json:"reason"`
	Archive        string  `json:"archive"`
	Key            string  `json:"key"`
	Position       float64 `json:"position"`
	score, minutes int
}

// A bad optional input should not poison the PostgreSQL transaction that
// stores Home preferences and the other independently authorized cards.
func briefSource(base appRequest, name string, read func() error) bool {
	if _, err := base.tx.ExecContext(base.ctx, "SAVEPOINT home_source"); err != nil {
		return false
	}
	err := read()
	if err == nil {
		_, err = base.tx.ExecContext(base.ctx, "RELEASE SAVEPOINT home_source")
		if err == nil {
			return true
		}
	}
	log.Printf("home briefing omitted %s source (%T)", name, err)
	_, _ = base.tx.ExecContext(base.ctx, "ROLLBACK TO SAVEPOINT home_source")
	_, _ = base.tx.ExecContext(base.ctx, "RELEASE SAVEPOINT home_source")
	return false
}

// Avoid building a complete Health report on every Home refresh. Never
// inspect app usage, places, journal entries, photos or heart-rate series.
func briefHealth(a, daily appRequest, includeDaily bool, midnight time.Time) (map[string]float64, error) {
	var entries []healthRow
	lo, hi := midnight.UnixMilli(), midnight.AddDate(0, 0, 1).UnixMilli()
	err := planItems(a, "entry", func(item appItem) error {
		if !item.Owned {
			return nil
		}
		var v healthEntry
		if err := json.Unmarshal(item.Data, &v); err != nil {
			return err
		}
		if (v.Type == "steps" || v.Type == "sleep") && v.At.UnixMilli() < hi && (v.End.UnixMilli() > lo || v.At.UnixMilli() >= lo) {
			entries = append(entries, healthRow{item.ID, item.Version, item.Changed, v})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if !includeDaily {
		return healthDays(entries, midnight, 1)[0].Values, nil
	}
	var records []dailyRecord
	for _, kind := range []string{"measurement", "sleep"} {
		err = planItems(daily, kind, func(item appItem) error {
			if !item.Owned {
				return nil
			}
			var v dailyRecord
			if err := json.Unmarshal(item.Data, &v); err != nil {
				return err
			}
			if (v.Kind == "sleep" || v.Kind == "measurement" && v.Category == "steps") && v.Start < hi && (v.Start >= lo || v.End > lo) {
				records = append(records, v)
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	// Reuse Daily's overlap and sensor precedence rules.
	report := dailyReport(midnight, 1, records, entries, nil, focusState{}, nil, nil)
	return report["days"].([]dailyDay)[0].Values, nil
}

// Preserve the occurrence date, including tomorrow's read-only subscriptions.
// The source item may have been created long before this recurring occurrence.
func briefAgenda(id string, v dailyRecord, now, midnight time.Time) (briefAction, bool) {
	if v.Done {
		return briefAction{}, false
	}
	start, end, yes := dailyOccurs(v, midnight)
	score := 7
	if !yes || max(end, start+1) <= now.UnixMilli() {
		if now.Hour() < 18 {
			return briefAction{}, false
		}
		start, _, yes = dailyOccurs(v, midnight.AddDate(0, 0, 1))
		if !yes {
			return briefAction{}, false
		}
		if v.Kind == "task" || time.UnixMilli(start).In(midnight.Location()).Hour() >= 12 {
			return briefAction{}, false
		}
		score = 5
	}
	when := time.UnixMilli(start).In(midnight.Location())
	if when.Before(now.Add(30 * time.Minute)) {
		score = 35
	}
	label := "Today at " + when.Format("15:04")
	if !when.Before(midnight.AddDate(0, 0, 1)) {
		label = "Tomorrow at " + when.Format("15:04")
	}
	if start <= now.UnixMilli() {
		label = "Under way since " + when.Format("15:04")
	}
	return briefAction{App: "daily", Kind: "agenda", ID: id, Title: v.Title, Reason: label, Archive: lifeKey(when), score: score, minutes: int(start / 60000)}, true
}

func briefFree(now time.Time, records []dailyRecord) int {
	// A meeting just past midnight still limits this evening's available time.
	until := now.Add(time.Hour)
	free := 60
	for _, v := range records {
		if v.Done || !slices.Contains([]string{"event", "appointment", "shift", "block"}, v.Kind) {
			continue
		}
		start, _, ok := dailyBetween(v, now, until.Add(time.Duration(max(5, v.Before))*time.Minute))
		if ok {
			free = min(free, max(0, int((start-now.UnixMilli())/60000)-max(5, v.Before)))
		}
	}
	return free
}

func (s *server) homeBrief(base appRequest, r *http.Request, raw json.RawMessage) (fields, error) {
	var input struct{ Op, Key, Zone, Day string }
	if len(raw) > 0 && json.Unmarshal(raw, &input) != nil {
		return nil, bad("Check briefing settings")
	}
	pref, zone := memberLocalTime(base)
	if pref.WeatherCity != nil {
		if loc, err := time.LoadLocation(pref.WeatherCity.Zone); err == nil {
			zone = loc
		}
	}
	if zone == nil {
		zone = time.UTC
	}
	now := time.Now().In(zone)
	day := lifeKey(now)
	midnight := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, zone)
	partial := false
	entry, e := base.personal("briefing", "today")
	if e != nil {
		return nil, e
	}
	p := briefPrefs{}
	if entry.Version > 0 {
		if e = json.Unmarshal(entry.Data, &p); e != nil {
			return nil, e
		}
	}
	if p.Hidden == nil {
		p.Hidden = map[string]bool{}
	}
	if p.Day != day || p.Done == nil {
		p.Day = day
		p.Done = map[string]bool{}
		p.Signature = ""
	}
	if len(input.Key) > 128 {
		return nil, bad("Check briefing action")
	}
	topics := []string{"daily", "projects", "health", "music", "cinema"}
	switch input.Op {
	case "done", "dismiss":
		if day == input.Day && len(p.Done) < 128 {
			p.Done[input.Key] = input.Op == "done"
		}
	case "reset":
		p.Done = map[string]bool{}
	case "topic", "priority":
		if !slices.Contains(topics, input.Key) {
			return nil, bad("Check briefing topic")
		}
		if input.Op == "topic" {
			p.Hidden[input.Key] = !p.Hidden[input.Key]
		} else if p.Priority == input.Key {
			p.Priority = ""
		} else {
			p.Priority = input.Key
		}
	case "", "edit-copy":
	default:
		return nil, bad("Unknown briefing action")
	}
	source := func(app string) (appRequest, bool) {
		if p.Hidden[app] {
			return appRequest{}, false
		}
		a, ok, e := s.wellbeingSource(base, app, true)
		return a, ok && e == nil && !a.Restricted
	}
	phase := briefingPeriod(now.Hour())
	cards := []briefAction{}
	window := 0
	focus := 0
	completed := 0
	nightAgenda := false
	add := func(x briefAction) {
		for _, old := range cards {
			if old.App == x.App && old.Kind == x.Kind && old.ID == x.ID && old.Archive == x.Archive {
				return
			}
		}
		x.Key = digest(day + "/" + x.App + "/" + x.Kind + "/" + x.ID + "/" + x.Archive)
		if _, exists := p.Done[x.Key]; exists {
			return
		}
		if x.App == p.Priority {
			x.score += 6
		}
		cards = append(cards, x)
	}
	daily, dailyAllowed := source("daily")
	var items []appItem
	var records []dailyRecord
	hasCalendar := dailyAllowed && briefSource(base, "daily", func() error {
		var err error
		items, records, err = wellbeingCalendar(daily, []string{"task", "event", "appointment", "shift", "block"}, true)
		return err
	})
	if dailyAllowed && !hasCalendar {
		partial = true
	}
	shift := false
	if hasCalendar {
		window = briefFree(now, records)
		for i, v := range records {
			if v.Kind == "shift" && !v.Done {
				_, _, active := dailyBetween(v, now, now.Add(30*time.Minute))
				shift = shift || active
			}
			if v.Done && v.Kind == "task" {
				if _, _, yes := dailyOccurs(v, midnight); yes {
					completed++
				}
			}
			if x, ok := briefAgenda(items[i].ID, v, now, midnight); ok {
				if phase == "night" && (v.Kind == "task" || time.UnixMilli(int64(x.minutes)*60000).After(now.Add(14*time.Hour))) {
					continue
				}
				add(x)
			}
		}
		if m, ok := source("mind"); ok {
			var t focusState
			if !briefSource(base, "focus", func() error {
				var err error
				t, err = wellbeingFocus(m)
				return err
			}) {
				partial = true
			} else {
				logged, prior, n := 0, 0, 0
				for _, v := range t.History {
					when := time.UnixMilli(v.At).In(zone)
					if lifeKey(when) == day {
						logged += v.Minutes
					} else if !when.Before(midnight.AddDate(0, 0, -7)) && when.Before(midnight) {
						prior += v.Minutes
						n++
					}
				}
				if t.active() {
					add(briefAction{App: "daily", Kind: "focus", ID: "active", Title: "Return to your focus timer", Reason: t.Plan.Label, score: 40})
				} else if window >= 5 && phase != "night" && phase != "evening" {
					focus = min(t.Plan.Work, window)
					if n > 0 {
						focus = min(window, max(5, prior/n))
					}
					if logged > 0 {
						add(briefAction{App: "daily", Kind: "focus", ID: fmt.Sprint(focus), Title: fmt.Sprintf("%d minutes focused today", logged), Reason: fmt.Sprintf("Your Daily goal is %d minutes.", t.Plan.Goal), score: 4})
					}
				}
			}
		}
	}
	if a, ok := source("projects"); ok {
		before, prior := len(cards), completed
		if !briefSource(base, "projects", func() error {
			return planItems(a, "project", func(x appItem) error {
				v := projectRecord{x: x}
				if err := json.Unmarshal(x.Data, &v.projectData); err != nil {
					return err
				}
				if v.Status != "Active" || v.role(a.ID) == "" {
					return nil
				}
				for _, t := range v.Tasks {
					if t.Assignee != "" && t.Assignee != a.ID {
						continue
					}
					if finished, err := time.Parse(time.RFC3339, t.Completed); t.Stage == "Done" && (err == nil && lifeKey(finished.In(zone)) == day || err != nil && strings.HasPrefix(t.Completed, day)) {
						completed++
					}
					rank, why := v.rank(t, now, window)
					if rank < 0 || t.Assignee != "" && t.Assignee != a.ID {
						continue
					}
					mins := max(0, t.Minutes-t.Logged)
					if !briefRelevant(t, day, phase) {
						continue
					}
					why = "Continue where you left off"
					switch {
					case t.Due == day:
						why = "Due today"
					case t.Due != "" && t.Due < day:
						why = "Past due"
					case t.Stage != "Doing":
						why = "Starts today"
					}
					if mins > 0 {
						why += fmt.Sprintf(". About %d minutes left", mins)
					}
					add(briefAction{App: "projects", ID: x.ID, Kind: "task", Archive: t.Title, Title: t.Title, Reason: v.Title + " · " + why, score: rank + 6, minutes: mins})
				}
				return nil
			})
		}) {
			partial = true
			cards, completed = cards[:before], prior
		}
	}
	if a, ok := source("health"); ok {
		var v map[string]float64
		if briefSource(base, "health", func() error {
			var err error
			v, err = briefHealth(a, daily, dailyAllowed, midnight)
			return err
		}) {
			if v["sleep"] > 0 && phase == "morning" {
				add(briefAction{App: "health", Kind: "sleep", Archive: day, Title: lifeNum(v["sleep"]) + " hours of sleep recorded", Reason: "Open Health for your recent sleep pattern.", score: 5})
			}
			if v["steps"] > 0 && phase == "night" {
				add(briefAction{App: "health", Kind: "activity", Archive: day, Title: lifeNum(v["steps"]) + " steps recorded today", Reason: "Your progress is saved. It can wait until morning.", score: 1})
			} else if v["steps"] > 0 {
				add(briefAction{App: "health", Kind: "activity", Archive: day, Title: lifeNum(v["steps"]) + " steps so far", Reason: "See your activity and training goals in Health.", score: 4})
			}
		} else {
			partial = true
		}
	}
	slices.SortStableFunc(cards, func(a, b briefAction) int {
		if a.score == b.score {
			return a.minutes - b.minutes
		}
		return b.score - a.score
	})
	shown := []briefAction{}
	counts := map[string]int{}
	for _, x := range cards {
		if phase == "night" && x.Kind == "agenda" {
			if nightAgenda {
				continue
			}
			nightAgenda = true
		}
		if len(shown) == 3 {
			break
		}
		if counts[x.App] >= 2 || x.App == "health" && counts[x.App] > 0 {
			continue
		}
		counts[x.App]++
		shown = append(shown, x)
	}
	if len(shown) > 0 && shown[0].App == "projects" && shown[0].minutes > 0 {
		focus = min(focus, shown[0].minutes)
	}
	if phase == "evening" && window >= 10 && !shift && len(shown) < 3 && (len(shown) == 0 || shown[0].score < 15) {
		later := briefAction{}
		if !p.Hidden["cinema"] && phase == "evening" {
			if !briefSource(base, "cinema", func() error {
				if actor, err := cinemaMember(base.ctx, base.tx, r); err == nil && canContinue(actor) {
					var item string
					if base.tx.QueryRowContext(base.ctx, "SELECT c.item FROM lifeos_playing c JOIN cinema_objects o ON o.id=c.item WHERE c.member=$1 AND NOT c.playing AND NOT o.concealed AND o.state='ready' ORDER BY c.changed DESC LIMIT 1", base.ID).Scan(&item) == nil {
						if x, e := cinemaOne(base.ctx, base.tx, actor, item, false); e == nil && !x.Progress.Watched && x.Progress.Position > 0 && x.Progress.Duration > x.Progress.Position && x.Progress.Duration-x.Progress.Position <= float64(window*60) {
							later = briefAction{App: "cinema", Kind: "continue", ID: x.ID, Title: "Continue " + x.Metadata.Title, Reason: "For later · Resume where you stopped.", Position: x.Progress.Position}
						}
					}
				}
				return nil
			}) {
				partial = true
				later = briefAction{}
			}
		}
		if a, ok := source("music"); ok && later.App == "" {
			if !briefSource(base, "music", func() error {
				rows, err := a.tx.QueryContext(a.ctx, appItemQuery+" AND i.kind='progress' AND i.owner=$2 AND EXISTS(SELECT 1 FROM lifeos_item e WHERE e.app=i.app AND e.kind='episode' AND e.id=i.parent AND e.owner=$2) ORDER BY i.changed DESC LIMIT 80", a.App, a.ID)
				if err != nil {
					return err
				}
				var top musicPosition
				var id string
				for rows.Next() {
					x, e := a.readItem(rows)
					if e != nil {
						rows.Close()
						return e
					}
					var pos musicPosition
					if json.Unmarshal(x.Data, &pos) != nil || pos.Archived || pos.Duration <= 0 {
						continue
					}
					resume := !pos.Played && pos.Position > 0 && pos.Position < pos.Duration
					remaining := pos.Duration
					if resume {
						remaining -= pos.Position
					}
					topResume := !top.Played && top.Position > 0 && top.Position < top.Duration
					if remaining <= float64(window*60) && (resume || pos.Count > 1 || pos.Favorite) && (id == "" || resume && !topResume || resume == topResume && pos.Count > top.Count) {
						top = pos
						id = x.Parent
					}
				}
				rows.Close()
				if err := rows.Err(); err != nil {
					return err
				}
				if id != "" {
					if x, e := a.get(id, false); e == nil && x.Kind == "episode" {
						var m recording
						if json.Unmarshal(x.Data, &m) == nil {
							later = briefAction{App: "music", Kind: "episode", ID: id, Title: "Replay " + m.Title, Reason: fmt.Sprintf("For later · %s, %d minutes", m.Artist, int(top.Duration/60))}
							if !top.Played && top.Position > 0 && top.Position < top.Duration {
								later.Position = top.Position
								later.Title = "Continue " + m.Title
								later.Reason = fmt.Sprintf("%s · About %d minutes left", m.Artist, max(1, int((top.Duration-top.Position+30)/60)))
							}
						}
					}
				}
				return nil
			}) {
				partial = true
				later = briefAction{}
			}
		}
		if later.App != "" {
			cards = shown
			add(later)
			shown = cards
		}
	}
	// Advice is reusable while the same facts are presented. The text of
	// each factual slot (including minute counts) is always filled live.
	styleKey := digest(fmt.Sprintf("v2|%s|%s|%s|%d|%t|%v|%s|%t|%t|%t", day, zone, phase, completed, hasCalendar, p.Hidden, p.Priority, focus >= 5, shift, window >= 10))
	lead := briefingLead(phase, completed, window, hasCalendar)
	alternatives := briefVoices(phase, lead, completed, window, hasCalendar)
	advice := briefAdvice(phase, shown, focus, window, shift)
	if len(shown) > 0 {
		styleKey = digest(styleKey + shown[0].Key + fmt.Sprint(focus > 0, shown[0].minutes > window))
	}
	// Only the server can fill factual slots. The editor never sees titles or IDs.
	draft := newBriefDraft(phase, completed, focus, window, shift, shown)
	for _, action := range shown {
		styleKey = digest(styleKey + action.Key + action.Title + action.Reason)
	}
	offerStyle := false
	cloudAllowed := false
	if hasCalendar && coachConfigured() && !partial {
		_, profile, err := decodeCoach(daily.personalSnapshot("coach-profile", "settings"))
		if err == nil && profile["cloud"] == "yes" && profile["events"] == "yes" {
			cloudAllowed = true
			offerStyle = p.StyleKey != styleKey
			if offerStyle && input.Op == "edit-copy" && input.Key == styleKey {
				prompt, _ := json.Marshal(fields{"edition": phase, "facts": draft.facts, "topic": draft.topic, "allowed_words": strings.Join(strings.Fields(draft.words()), " ")})
				value, _ := s.coachCompletion(daily, "home-style", briefEditorialInstruction, string(prompt), "", true)
				p.StyleKey = styleKey
				p.Style = ""
				if _, ok := draft.render(value); ok {
					p.Style = strings.TrimSpace(value)
				}
				offerStyle = false
			}
		}
	}
	if day[len(day)-1]%2 == 0 {
		lead = alternatives["B"]
	}
	if shift {
		lead = "Your shift is first. Keep this check-in short."
	} else if !partial && hasCalendar && len(shown) == 0 && focus == 0 && window >= 30 {
		switch phase {
		case "night":
			lead = "That’s all for tonight. Have a quiet night."
		case "evening":
			lead = "There’s room for a break in the next half hour."
		case "morning":
			lead = "You have half an hour before the next calendar block. Pick one thing to begin."
		default:
			lead = "Your next half hour looks clear."
		}
		if completed > 0 {
			lead = fmt.Sprintf("You checked off %d %s today. ", completed, map[bool]string{true: "task", false: "tasks"}[completed == 1]) + lead
		}
	}

	if !shift && hasCalendar && len(advice) > 0 {
		key := "1"
		if day[len(day)-1]%2 == 0 && advice["2"] != "" {
			key = "2"
		}
		lead += " " + advice[key]
	}
	if cloudAllowed && p.StyleKey == styleKey {
		if composed, ok := draft.render(p.Style); ok {
			lead = composed
		}
	}
	speech := lead
	signature := fmt.Sprintf("%s/%d/%t/%t", phase, completed, focus > 0, shift)
	for i, x := range shown {
		signature += x.Key + x.Title + x.Reason
		if i == 0 {
			speech += " First, " + x.Title + ". " + x.Reason + "."
		} else {
			speech += " " + x.Title + ". " + x.Reason + "."
		}
	}
	if focus > 0 && (len(shown) == 0 || shown[0].App != "projects" || len(advice) == 0) {
		speech += fmt.Sprintf(" A %d minute focus session fits here.", focus)
	}
	signature = digest(styleKey + signature + lead)
	changed := p.Signature != "" && p.Signature != signature
	if changed || entry.Version == 0 || input.Op != "" || p.Signature == "" {
		p.Signature = signature
		if _, e = base.save(entry, p); e != nil {
			return nil, e
		}
	}
	return fields{"zone": zone.String(), "edition": signature, "styleKey": styleKey, "offerStyle": offerStyle, "owner": base.ID, "day": day, "period": phase, "lead": strings.TrimSpace(lead), "items": shown, "minutes": focus, "audio": speech, "changed": changed, "priority": p.Priority, "hidden": p.Hidden, "reviewed": len(p.Done), "partial": partial}, nil
}
