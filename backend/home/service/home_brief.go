package service

import (
	"encoding/json"
	"fmt"
	cinemamodel "lifeos/backend/cinema/model"
	dailymodel "lifeos/backend/daily/model"
	dailyrecords "lifeos/backend/daily/records"
	healthmodel "lifeos/backend/health/model"
	homemodel "lifeos/backend/home/model"
	"lifeos/backend/internal/platform"
	musicmodel "lifeos/backend/music/model"
	projectspkg "lifeos/backend/projects"
	systemmodel "lifeos/backend/system/model"
	"net/http"
	"slices"
	"strings"
	"time"
)

// Avoid building a complete Health report on every Home refresh. Never
// inspect app usage, places, journal entries, photos or heart-rate series.
func briefHealth(a, daily platform.AppRequest, includeDaily bool, midnight time.Time) (map[string]float64, error) {
	var entries []healthmodel.HealthRow
	lo, hi := midnight.UnixMilli(), midnight.AddDate(0, 0, 1).UnixMilli()
	err := dailymodel.PlanItems(a, "entry", func(item platform.AppItem) error {
		if !item.Owned {
			return nil
		}
		var v healthmodel.HealthEntry
		if err := json.Unmarshal(item.Data, &v); err != nil {
			return err
		}
		if (v.Type == "steps" || v.Type == "sleep") && v.At.UnixMilli() < hi && (v.End.UnixMilli() > lo || v.At.UnixMilli() >= lo) {
			entries = append(entries, healthmodel.HealthRow{ID: item.ID, Version: item.Version, Changed: item.Changed, Entry: v})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if !includeDaily {
		return healthmodel.HealthDays(entries, midnight, 1)[0].Values, nil
	}
	var records []dailyrecords.DailyRecord
	for _, kind := range []string{"measurement", "sleep"} {
		err = dailymodel.PlanItems(daily, kind, func(item platform.AppItem) error {
			if !item.Owned {
				return nil
			}
			var v dailyrecords.DailyRecord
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
	report := dailyrecords.DailyReport(midnight, 1, records, entries, nil, dailymodel.FocusState{}, nil, nil)
	return report["days"].([]dailymodel.DailyDay)[0].Values, nil
}

// Preserve the occurrence date, including tomorrow's read-only subscriptions.
// The source item may have been created long before this recurring occurrence.
func BriefAgenda(id string, v dailyrecords.DailyRecord, now, midnight time.Time) (homemodel.BriefAction, bool) {
	if v.Done {
		return homemodel.BriefAction{}, false
	}
	start, end, yes := dailyrecords.DailyOccurs(v, midnight)
	score := 7
	if !yes || max(end, start+1) <= now.UnixMilli() {
		if now.Hour() < 18 {
			return homemodel.BriefAction{}, false
		}
		start, _, yes = dailyrecords.DailyOccurs(v, midnight.AddDate(0, 0, 1))
		if !yes {
			return homemodel.BriefAction{}, false
		}
		if v.Kind == "task" || time.UnixMilli(start).In(midnight.Location()).Hour() >= 12 {
			return homemodel.BriefAction{}, false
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
	return homemodel.BriefAction{App: "daily", Kind: "agenda", ID: id, Title: v.Title, Reason: label, Archive: dailymodel.LifeKey(when), Score: score, Minutes: int(start / 60000)}, true
}

func BriefFree(now time.Time, records []dailyrecords.DailyRecord) int {
	// A meeting just past midnight still limits this evening's available time.
	until := now.Add(time.Hour)
	free := 60
	for _, v := range records {
		if v.Done || !slices.Contains([]string{"event", "appointment", "shift", "block"}, v.Kind) {
			continue
		}
		start, _, ok := dailyrecords.DailyBetween(v, now, until.Add(time.Duration(max(5, v.Before))*time.Minute))
		if ok {
			free = min(free, max(0, int((start-now.UnixMilli())/60000)-max(5, v.Before)))
		}
	}
	return free
}

func HomeBrief(s *platform.Server, base platform.AppRequest, r *http.Request, raw json.RawMessage) (platform.Fields, error) {
	var input struct{ Op, Key, Zone, Day string }
	if len(raw) > 0 && json.Unmarshal(raw, &input) != nil {
		return nil, platform.Bad("Check briefing settings")
	}
	pref, zone := systemmodel.MemberLocalTime(base)
	if pref.WeatherCity != nil {
		if loc, err := time.LoadLocation(pref.WeatherCity.Zone); err == nil {
			zone = loc
		}
	}
	if zone == nil {
		zone = time.UTC
	}
	now := time.Now().In(zone)
	day := dailymodel.LifeKey(now)
	midnight := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, zone)
	partial := false
	entry, e := base.Personal("briefing", "today")
	if e != nil {
		return nil, e
	}
	p := homemodel.BriefPrefs{}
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
		return nil, platform.Bad("Check briefing action")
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
			return nil, platform.Bad("Check briefing topic")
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
		return nil, platform.Bad("Unknown briefing action")
	}
	source := func(app string) (platform.AppRequest, bool) {
		if p.Hidden[app] {
			return platform.AppRequest{}, false
		}
		a, ok, e := dailymodel.WellbeingSource(s, base, app, true)
		return a, ok && e == nil && !a.Restricted
	}
	phase := homemodel.BriefingPeriod(now.Hour())
	cards := []homemodel.BriefAction{}
	window := 0
	focus := 0
	completed := 0
	nightAgenda := false
	add := func(x homemodel.BriefAction) {
		for _, old := range cards {
			if old.App == x.App && old.Kind == x.Kind && old.ID == x.ID && old.Archive == x.Archive {
				return
			}
		}
		x.Key = platform.Digest(day + "/" + x.App + "/" + x.Kind + "/" + x.ID + "/" + x.Archive)
		if _, exists := p.Done[x.Key]; exists {
			return
		}
		if x.App == p.Priority {
			x.Score += 6
		}
		cards = append(cards, x)
	}
	daily, dailyAllowed := source("daily")
	var items []platform.AppItem
	var records []dailyrecords.DailyRecord
	hasCalendar := dailyAllowed && homemodel.BriefSource(base, "daily", func() error {
		var err error
		items, records, err = dailyrecords.WellbeingCalendar(daily, []string{"task", "event", "appointment", "shift", "block"}, true)
		return err
	})
	if dailyAllowed && !hasCalendar {
		partial = true
	}
	shift := false
	if hasCalendar {
		window = BriefFree(now, records)
		for i, v := range records {
			if v.Kind == "shift" && !v.Done {
				_, _, active := dailyrecords.DailyBetween(v, now, now.Add(30*time.Minute))
				shift = shift || active
			}
			if v.Done && v.Kind == "task" {
				if _, _, yes := dailyrecords.DailyOccurs(v, midnight); yes {
					completed++
				}
			}
			if x, ok := BriefAgenda(items[i].ID, v, now, midnight); ok {
				if phase == "night" && (v.Kind == "task" || time.UnixMilli(int64(x.Minutes)*60000).After(now.Add(14*time.Hour))) {
					continue
				}
				add(x)
			}
		}
		if m, ok := source("mind"); ok {
			var t dailymodel.FocusState
			if !homemodel.BriefSource(base, "focus", func() error {
				var err error
				t, err = dailymodel.WellbeingFocus(m)
				return err
			}) {
				partial = true
			} else {
				logged, prior, n := 0, 0, 0
				for _, v := range t.History {
					when := time.UnixMilli(v.At).In(zone)
					if dailymodel.LifeKey(when) == day {
						logged += v.Minutes
					} else if !when.Before(midnight.AddDate(0, 0, -7)) && when.Before(midnight) {
						prior += v.Minutes
						n++
					}
				}
				if t.Active() {
					add(homemodel.BriefAction{App: "daily", Kind: "focus", ID: "active", Title: "Return to your focus timer", Reason: t.Plan.Label, Score: 40})
				} else if window >= 5 && phase != "night" && phase != "evening" {
					focus = min(t.Plan.Work, window)
					if n > 0 {
						focus = min(window, max(5, prior/n))
					}
					if logged > 0 {
						add(homemodel.BriefAction{App: "daily", Kind: "focus", ID: fmt.Sprint(focus), Title: fmt.Sprintf("%d minutes focused today", logged), Reason: fmt.Sprintf("Your Daily goal is %d minutes.", t.Plan.Goal), Score: 4})
					}
				}
			}
		}
	}
	if a, ok := source("projects"); ok {
		before, prior := len(cards), completed
		if !homemodel.BriefSource(base, "projects", func() error {
			return dailymodel.PlanItems(a, "project", func(x platform.AppItem) error {
				v := projectspkg.ProjectRecord{X: x}
				if err := json.Unmarshal(x.Data, &v.ProjectData); err != nil {
					return err
				}
				if v.Status != "Active" || v.Role(a.ID) == "" {
					return nil
				}
				for _, t := range v.Tasks {
					if t.Assignee != "" && t.Assignee != a.ID {
						continue
					}
					if finished, err := time.Parse(time.RFC3339, t.Completed); t.Stage == "Done" && (err == nil && dailymodel.LifeKey(finished.In(zone)) == day || err != nil && strings.HasPrefix(t.Completed, day)) {
						completed++
					}
					rank, why := v.Rank(t, now, window)
					if rank < 0 || t.Assignee != "" && t.Assignee != a.ID {
						continue
					}
					mins := max(0, t.Minutes-t.Logged)
					if !homemodel.BriefRelevant(t, day, phase) {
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
					add(homemodel.BriefAction{App: "projects", ID: x.ID, Kind: "task", Archive: t.Title, Title: t.Title, Reason: v.Title + " · " + why, Score: rank + 6, Minutes: mins})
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
		if homemodel.BriefSource(base, "health", func() error {
			var err error
			v, err = briefHealth(a, daily, dailyAllowed, midnight)
			return err
		}) {
			if v["sleep"] > 0 && phase == "morning" {
				add(homemodel.BriefAction{App: "health", Kind: "sleep", Archive: day, Title: dailymodel.LifeNum(v["sleep"]) + " hours of sleep recorded", Reason: "Open Health for your recent sleep pattern.", Score: 5})
			}
			if v["steps"] > 0 && phase == "night" {
				add(homemodel.BriefAction{App: "health", Kind: "activity", Archive: day, Title: dailymodel.LifeNum(v["steps"]) + " steps recorded today", Reason: "Your progress is saved. It can wait until morning.", Score: 1})
			} else if v["steps"] > 0 {
				add(homemodel.BriefAction{App: "health", Kind: "activity", Archive: day, Title: dailymodel.LifeNum(v["steps"]) + " steps so far", Reason: "See your activity and training goals in Health.", Score: 4})
			}
		} else {
			partial = true
		}
	}
	slices.SortStableFunc(cards, func(a, b homemodel.BriefAction) int {
		if a.Score == b.Score {
			return a.Minutes - b.Minutes
		}
		return b.Score - a.Score
	})
	shown := []homemodel.BriefAction{}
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
	if len(shown) > 0 && shown[0].App == "projects" && shown[0].Minutes > 0 {
		focus = min(focus, shown[0].Minutes)
	}
	if phase == "evening" && window >= 10 && !shift && len(shown) < 3 && (len(shown) == 0 || shown[0].Score < 15) {
		later := homemodel.BriefAction{}
		if !p.Hidden["cinema"] && phase == "evening" {
			if !homemodel.BriefSource(base, "cinema", func() error {
				if actor, err := cinemamodel.CinemaMember(base.Ctx, base.Tx, r); err == nil && cinemamodel.CanContinue(actor) {
					var item string
					if base.Tx.QueryRowContext(base.Ctx, "SELECT c.item FROM lifeos_playing c JOIN cinema_objects o ON o.id=c.item WHERE c.member=$1 AND NOT c.playing AND NOT o.concealed AND o.state='ready' ORDER BY c.changed DESC LIMIT 1", base.ID).Scan(&item) == nil {
						if x, e := cinemamodel.CinemaOne(base.Ctx, base.Tx, actor, item, false); e == nil && !x.Progress.Watched && x.Progress.Position > 0 && x.Progress.Duration > x.Progress.Position && x.Progress.Duration-x.Progress.Position <= float64(window*60) {
							later = homemodel.BriefAction{App: "cinema", Kind: "continue", ID: x.ID, Title: "Continue " + x.Metadata.Title, Reason: "For later · Resume where you stopped.", Position: x.Progress.Position}
						}
					}
				}
				return nil
			}) {
				partial = true
				later = homemodel.BriefAction{}
			}
		}
		if a, ok := source("music"); ok && later.App == "" {
			if !homemodel.BriefSource(base, "music", func() error {
				rows, err := a.Tx.QueryContext(a.Ctx, platform.AppItemQuery+" AND i.kind='progress' AND i.owner=$2 AND EXISTS(SELECT 1 FROM lifeos_item e WHERE e.app=i.app AND e.kind='episode' AND e.id=i.parent AND e.owner=$2) ORDER BY i.changed DESC LIMIT 80", a.App, a.ID)
				if err != nil {
					return err
				}
				var top musicmodel.MusicPosition
				var id string
				for rows.Next() {
					x, e := a.ReadItem(rows)
					if e != nil {
						rows.Close()
						return e
					}
					var pos musicmodel.MusicPosition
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
					if x, e := a.Get(id, false); e == nil && x.Kind == "episode" {
						var m musicmodel.Recording
						if json.Unmarshal(x.Data, &m) == nil {
							later = homemodel.BriefAction{App: "music", Kind: "episode", ID: id, Title: "Replay " + m.Title, Reason: fmt.Sprintf("For later · %s, %d minutes", m.Artist, int(top.Duration/60))}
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
				later = homemodel.BriefAction{}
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
	styleKey := platform.Digest(fmt.Sprintf("v2|%s|%s|%s|%d|%t|%v|%s|%t|%t|%t", day, zone, phase, completed, hasCalendar, p.Hidden, p.Priority, focus >= 5, shift, window >= 10))
	lead := homemodel.BriefingLead(phase, completed, window, hasCalendar)
	alternatives := homemodel.BriefVoices(phase, lead, completed, window, hasCalendar)
	advice := homemodel.BriefAdvice(phase, shown, focus, window, shift)
	if len(shown) > 0 {
		styleKey = platform.Digest(styleKey + shown[0].Key + fmt.Sprint(focus > 0, shown[0].Minutes > window))
	}
	// Only the server can fill factual slots. The editor never sees titles or IDs.
	draft := homemodel.NewBriefDraft(phase, completed, focus, window, shift, shown)
	for _, action := range shown {
		styleKey = platform.Digest(styleKey + action.Key + action.Title + action.Reason)
	}
	offerStyle := false
	cloudAllowed := false
	if hasCalendar && dailymodel.CoachConfigured() && !partial {
		_, profile, err := dailymodel.DecodeCoach(daily.PersonalSnapshot("coach-profile", "settings"))
		if err == nil && profile["cloud"] == "yes" && profile["events"] == "yes" {
			cloudAllowed = true
			offerStyle = p.StyleKey != styleKey
			if offerStyle && input.Op == "edit-copy" && input.Key == styleKey {
				prompt, _ := json.Marshal(platform.Fields{"edition": phase, "facts": draft.Facts, "topic": draft.Topic, "allowed_words": strings.Join(strings.Fields(draft.Words()), " ")})
				value, _ := dailyrecords.CoachCompletion(s, daily, "home-style", homemodel.BriefEditorialInstruction, string(prompt), "", true)
				p.StyleKey = styleKey
				p.Style = ""
				if _, ok := draft.Render(value); ok {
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
		if composed, ok := draft.Render(p.Style); ok {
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
	signature = platform.Digest(styleKey + signature + lead)
	changed := p.Signature != "" && p.Signature != signature
	if changed || entry.Version == 0 || input.Op != "" || p.Signature == "" {
		p.Signature = signature
		if _, e = base.Save(entry, p); e != nil {
			return nil, e
		}
	}
	return platform.Fields{"zone": zone.String(), "edition": signature, "styleKey": styleKey, "offerStyle": offerStyle, "owner": base.ID, "day": day, "period": phase, "lead": strings.TrimSpace(lead), "items": shown, "minutes": focus, "audio": speech, "changed": changed, "priority": p.Priority, "hidden": p.Hidden, "reviewed": len(p.Done), "partial": partial}, nil
}
