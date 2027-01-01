package main

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"slices"
	"strings"
	"time"
)

// Each source keeps its own encrypted, private ledger. We never persist a copy
// of another app's history. Duplicate snapshots replace a date rather than add XP.
type lifeLog struct {
	Days                                         map[string]lifeScore
	Goal                                         int
	Mode, Until, Route, Team, Season, Pin, Theme string
	Joined                                       string
	Reviews                                      map[string]bool
	Challenge, Experiment                        lifeQuest
	Memories                                     map[string]lifeMemory
	Hidden                                       []string
}
type lifeScore struct {
	ExperimentXP         int
	Skills               [6]int
	Bonus, Sessions      int
	KM                   float64
	Rest, Pause, Morning bool
}

func (d lifeScore) xp() int {
	n := d.Bonus + d.ExperimentXP
	for _, s := range d.Skills {
		n += s
	}
	return n
}

type lifeQuest struct {
	Metric, Outcome, Start, Question string
	Threshold                        float64
	Target, Days                     int
}
type lifeMemory struct {
	Place, Country, Text, Photo string
	Attached                    bool
}
type lifeInput struct {
	Trial                                                                       *trialCommand
	Attachment                                                                  string
	RemoveAttachment                                                            bool
	Zone, Action, Value, Day, Tab, Metric, Outcome, Text, Place, Country, Photo string
	Goal, Days                                                                  int
	Threshold                                                                   float64
}
type lifePanel struct {
	Title string   `json:"title"`
	Note  string   `json:"note,omitempty"`
	Rows  []fields `json:"rows"`
}

func panel(title, note string) *lifePanel {
	return &lifePanel{Title: title, Note: note, Rows: []fields{}}
}
func (p *lifePanel) row(title, text string, extras ...fields) {
	r := fields{"title": title, "text": text}
	for _, v := range extras {
		for k, b := range v {
			r[k] = b
		}
	}
	p.Rows = append(p.Rows, r)
}
func lifeAction(op, value string) fields { return fields{"op": op, "value": value} }
func lifeBar(at, maxValue float64) fields {
	return fields{"progress": min(1.0, max(0.0, at/max(1.0, maxValue)))}
}
func lifeNum(v float64) string   { return fmt.Sprintf("%g", math.Round(v*10)/10) }
func lifeKey(t time.Time) string { return t.Format(time.DateOnly) }
func lifeShift(key string, n int) string {
	d, _ := time.Parse(time.DateOnly, key)
	return lifeKey(d.AddDate(0, 0, n))
}

var lifeSkills = map[string][]string{
	"health": {"Endurance", "Strength", "Nutrition", "Hydration", "Recovery", "Mindfulness"},
	"daily":  {"Concentration", "Organization", "Consistency", "Time management", "Discipline", "Digital wellbeing"},
}
var lifeSources = []string{"daily", "health", "music", "cinema", "learning", "finance", "projects", "hobbies", "routes"}
var lifeRoutes = []string{"Cairo to Alexandria", "The Nile", "Across Europe", "Around Japan", "Around the world", "Silk Road"}
var lifeMetrics = []string{"focus", "completed", "screen", "steps", "water", "exercise", "sleep", "meditation", "mood", "work", "planned", "protein", "kcal", "energy", "night", "switches", "Walking km", "social", "morning exercise", "afternoon focus", "session length"}

func lifeUnit(key string) string {
	switch key {
	case "sleep":
		return " h"
	case "Walking km":
		return " km"
	case "water":
		return " ml"
	case "protein":
		return " g"
	case "social", "morning exercise", "afternoon focus", "session length", "focus", "screen", "exercise", "meditation", "work", "planned", "night":
		return " min"
	}
	return ""
}
func lifeRead(a appRequest) (appItem, lifeLog, error) {
	row, err := a.personal("life-progress", "v1")
	lg := lifeLog{Reviews: map[string]bool{}, Goal: 4, Mode: "Standard", Days: map[string]lifeScore{}, Memories: map[string]lifeMemory{}, Season: "On", Theme: "Default"}
	if err == nil && row.Version > 0 {
		err = json.Unmarshal(row.Data, &lg)
	}
	return row, lg, err
}
func lifeApply(l *lifeLog, in lifeInput, now time.Time) error {
	today := lifeKey(now)
	switch in.Action {
	case "", "view":
	case "goal":
		if in.Goal < 1 || in.Goal > 7 {
			return bad("Choose 1 to 7 active days")
		}
		l.Goal = in.Goal
	case "mode":
		if !slices.Contains([]string{"Standard", "Light week", "Recovery", "Vacation"}, in.Value) {
			return bad("Invalid pace")
		}
		l.Mode = in.Value
		l.Until = lifeShift(today, 6)
	case "route":
		if in.Value != "" && !slices.Contains(lifeRoutes, in.Value) {
			return bad("Unknown route")
		}
		l.Route = in.Value
	case "review":
		if l.Reviews == nil {
			l.Reviews = map[string]bool{}
		}
		l.Reviews[lifeWeek(today)] = true
	case "theme":
		threshold := map[string]int{"Aurora": 150, "Sunset": 500, "Ocean": 1000}[in.Value]
		if threshold > 0 && !lifeUnlock(*l, threshold) {
			return bad("Unlock this theme first")
		}
		if !slices.Contains([]string{"Default", "Aurora", "Sunset", "Ocean"}, in.Value) {
			return bad("Choose a theme")
		}
		l.Theme = in.Value
	case "pin":
		if len(in.Value) > 80 {
			return bad("Choose a badge")
		}
		l.Pin = in.Value
	case "season":
		if l.Season == "On" {
			l.Season = "Off"
		} else {
			l.Season = "On"
		}
	case "team":
		if !slices.Contains([]string{"", "walk", "focus", "study"}, in.Value) {
			return bad("Choose a group goal")
		}
		if l.Team != in.Value {
			l.Joined = today
		}
		l.Team = in.Value
	case "hide":
		if !slices.Contains(lifeSources, in.Value) {
			return bad("Unknown source")
		}
		if n := slices.Index(l.Hidden, in.Value); n >= 0 {
			l.Hidden = slices.Delete(l.Hidden, n, n+1)
		} else {
			l.Hidden = append(l.Hidden, in.Value)
		}
	case "memory":
		if _, e := time.Parse(time.DateOnly, in.Day); e != nil || in.Day > today || len(in.Text) > 1200 || len(in.Place) > 100 || len(in.Country) > 100 || len(in.Photo) > 512 {
			return bad("Check the date or shorten the memory")
		}
		if in.Photo != "" && !strings.HasPrefix(in.Photo, "https://") {
			return bad("Use an HTTPS photo link")
		}
		attached := (l.Memories[in.Day].Attached && !in.RemoveAttachment) || in.Attachment != ""
		if !attached && in.Text == "" && in.Place == "" && in.Country == "" && in.Photo == "" {
			delete(l.Memories, in.Day)
		} else {
			l.Memories[in.Day] = lifeMemory{in.Place, in.Country, in.Text, in.Photo, attached}
		}
	case "challenge", "experiment":
		q := lifeQuest{}
		if in.Metric != "" {
			if !slices.Contains(lifeMetrics, in.Metric) || in.Threshold <= 0 || in.Threshold > 1000000 || in.Goal < 1 || in.Goal > 7 || in.Days < 7 || in.Days > 42 || len(in.Text) > 140 {
				return bad("Choose a metric, threshold and 7–42 days")
			}
			if in.Action == "experiment" && (!slices.Contains(lifeMetrics, in.Outcome) || in.Metric == in.Outcome) {
				return bad("Choose two different measures")
			}
			q = lifeQuest{in.Metric, in.Outcome, today, in.Text, in.Threshold, in.Goal, in.Days}
		}
		if in.Action == "experiment" {
			l.Experiment = q
		} else {
			if in.Metric != "" && !slices.Contains([]string{"focus", "completed", "screen", "steps", "meditation"}, in.Metric) {
				return bad("Choose a supported habit")
			}
			q.Question = ""
			l.Challenge = q
		}
	default:
		return bad("Unknown progress action")
	}
	return nil
}

func lifeScores(app string, days []healthDay, goals map[string]float64, log *lifeLog, today string) []fields {
	var rows []fields
	for _, d := range days {
		values := d.Values
		if d.Day > today {
			continue
		}
		previous := log.Days[d.Day]
		score := lifeScore{ExperimentXP: previous.ExperimentXP, Bonus: previous.Bonus, Pause: previous.Pause, Morning: values["morning"] > 0}
		award := func(skill int, title string, n int, ok bool) {
			if ok {
				score.Skills[skill] += n
			}
			if d.Day == today {
				rows = append(rows, fields{"title": title, "text": lifeSkills[app][skill], "xp": n, "earned": ok})
			}
		}
		if app == "health" {
			if n := goals["steps"]; n > 0 {
				award(0, "Meet your walking goal", 50, values["steps"] >= n)
			}
			score.KM = math.Max(0, values["Walking km"])
			if score.KM == 0 && values["steps"] > 0 {
				score.KM = values["steps"] * 0.00072
			}
			award(1, "Complete a workout", 75, values["exercise"] > 0)
			award(2, "Record a meal", 10, values["kcal"] > 0 || values["meals"] > 0)
			if n := goals["protein"]; n > 0 {
				award(2, "Meet your protein target", 40, values["protein"] >= n)
			}
			if n := goals["water"]; n > 0 {
				award(3, "Reach your hydration target", 40, values["water"] >= n)
			}
			award(4, "Follow your evening routine", 30, values["windDown"] > 0)
			award(5, "Take a meditation break", 25, values["meditation"] > 0)
		} else {
			score.Sessions = int(values["sessions"])
			if score.Sessions == 0 && values["focus"] > 0 {
				score.Sessions = 1
			}
			award(0, "Finish a focus session", 30, score.Sessions > 0)
			award(1, "Finish a priority task", 40, values["priority"] > 0)
			award(2, "Plan tomorrow", 15, values["tomorrow"] > 0)
			award(3, "Take a scheduled break", 15, values["breaks"] > 0)
			award(4, "Complete your priorities", 75, values["priorities"] > 0 && values["priority"] >= values["priorities"])
			award(5, "Finish work on schedule", 30, values["planned"] > 0 && values["work"] > 0 && values["work"] <= values["planned"] && d.Day < today)
		}
		if app == "daily" {
			award(5, "Stay within your social media budget", 50, values["budgetTracked"] > 0 && values["overBudget"] == 0 && d.Day < today)
			award(2, "Complete your weekly review", 50, log.Reviews[lifeWeek(d.Day)] && d.Day == lifeWeek(d.Day))
		}
		score.Rest = previous.Rest || values["rest"] > 0 || (d.Day == today && log.Mode == "Recovery")
		if score.Rest && app == "health" {
			award(4, "Planned recovery", 50, values["exercise"] == 0 && d.Day < today)
		}
		if score.xp() > 0 || score.KM > 0 || score.Rest || score.Pause || score.Morning {
			log.Days[d.Day] = score
		} else {
			delete(log.Days, d.Day)
		}
	}
	slices.SortStableFunc(rows, func(i, j fields) int {
		if i["earned"] == j["earned"] {
			return 0
		}
		if i["earned"] == true {
			return -1
		}
		return 1
	})
	return rows
}
func lifeWeek(key string) string {
	d, _ := time.Parse(time.DateOnly, key)
	return lifeShift(key, -(int(d.Weekday())+6)%7)
}
func lifeSummary(l lifeLog, today string) (xp, month, active, streak int, km float64, skills [6]int) {
	counts := map[string]int{}
	rest := map[string]bool{}
	for day, score := range l.Days {
		if day > today {
			continue
		}
		n := score.xp()
		xp += n
		km += score.KM
		if day[:7] == today[:7] {
			month += n
		}
		for i, v := range score.Skills {
			skills[i] += v
		}
		week := lifeWeek(day)
		if n > 0 {
			counts[week]++
		}
		if score.Rest || score.Pause {
			rest[week] = true
		}
	}
	week := lifeWeek(today)
	active = counts[week]
	for i := 0; i < len(counts)+len(rest)+2; i++ {
		key := lifeShift(week, -7*i)
		if counts[key] >= l.Goal {
			streak++
		} else if !rest[key] && i > 0 {
			break
		}
	}
	return
}
func lifeStats(days []healthDay, key string, start, last string) (float64, int, []float64) {
	total := 0.
	count := 0
	series := []float64{}
	for _, d := range days {
		if d.Day < start || d.Day > last {
			continue
		}
		if n, ok := d.Values[key]; ok {
			total += n
			count++
			series = append(series, n)
		} else {
			series = append(series, -1)
		}
	}
	return total, count, series
}
func lifeQuestInfo(q lifeQuest, days []healthDay, today string) (int, int, []float64, []float64) {
	n, observed := 0, 0
	a, b := []float64{}, []float64{}
	for _, d := range days {
		if d.Day < q.Start || d.Day >= lifeShift(q.Start, q.Days) || d.Day > today {
			continue
		}
		v, ok := d.Values[q.Metric]
		if !ok {
			continue
		}
		hit := v >= q.Threshold
		if q.Metric == "screen" || q.Metric == "social" || q.Metric == "night" || q.Metric == "switches" {
			if d.Day == today {
				continue
			}
			hit = v <= q.Threshold
		}
		observed++
		if hit {
			n++
		}
		if out, ok := d.Values[q.Outcome]; ok && d.Day < today {
			if hit {
				a = append(a, out)
			} else {
				b = append(b, out)
			}
		}
	}
	return n, observed, a, b
}
func lifeDayValues(days []healthDay) map[string]map[string]float64 {
	byDay := map[string]map[string]float64{}
	for _, d := range days {
		byDay[d.Day] = d.Values
	}
	return byDay
}
func lifeAddTasks(days []healthDay, items []appItem, records []dailyRecord, focus focusState, loc *time.Location) {
	idx := lifeDayValues(days)
	for i, r := range records {
		at := time.UnixMilli(r.Start).In(loc)
		key := lifeKey(at)
		if r.Kind == "completion" && at.Hour() < 10 && idx[key] != nil {
			idx[key]["morning"]++
		}
		if r.Kind == "plan" || r.Kind == "task" || r.Kind == "block" {
			if v := idx[lifeShift(key, -1)]; v != nil && i < len(items) && items[i].Owned && lifeKey(items[i].Created.In(loc)) == lifeShift(key, -1) {
				v["tomorrow"]++
			}
		}
		if v := idx[key]; v != nil {
			switch r.Kind {
			case "task":
				if r.Priority == "High" || r.Priority == "high" || r.Priority == "urgent" {
					v["priorities"]++
					if r.Done {
						v["priority"]++
					}
				}
				if r.Done {
					v["tasks"]++
				}
			case "block":
				if r.Done && strings.EqualFold(r.Category, "break") {
					v["breaks"]++
				}
			}
		}
	}
	seen := map[string]bool{}
	for _, r := range focus.History {
		key := fmt.Sprintf("%s/%d/%d", r.Session, r.Round, r.At)
		if seen[key] {
			continue
		}
		seen[key] = true
		if v := idx[lifeKey(time.UnixMilli(r.At).In(loc))]; v != nil {
			v["sessions"]++
		}
	}
	for _, d := range days {
		if d.Values["tasks"] > d.Values["completed"] {
			d.Values["completed"] = d.Values["tasks"]
		}
	}
}

func (s *server) lifeProgress(a appRequest, r *http.Request) (any, error) {
	var in lifeInput
	if e := decode(r, &in); e != nil {
		return nil, e
	}
	p, loc := memberLocalTime(a)
	if p.TimeZone == "" {
		var e error
		loc, e = wellbeingZone(s, in.Zone)
		if e != nil {
			return nil, e
		}
	}
	now := time.Now().In(loc)
	if in.Trial != nil {
		return s.trialAPI(a, in, now)
	}
	today := lifeKey(now)
	if in.Day == "" {
		in.Day = today
	}
	day, e := time.ParseInLocation(time.DateOnly, in.Day, loc)
	if e != nil || in.Day > today || day.Year() < 1900 {
		return nil, bad("Choose a date through today")
	}
	if in.Action == "team" && in.Value != "" && a.Restricted {
		return nil, forbidden
	}
	if in.Action == "team" && in.Value != "" && ((a.App == "health") != (in.Value == "walk")) {
		return nil, bad("Choose a goal in this app")
	}
	item, lg, e := lifeRead(a)
	if e != nil {
		return nil, e
	}
	if lg.Until < today {
		lg.Mode = "Standard"
	}
	if in.Action == "memory" && (a.App != "daily" || !slices.Contains([]string{"moments", "map", "wrapped"}, in.Tab)) {
		return nil, forbidden
	}
	if e = lifeApply(&lg, in, now); e != nil {
		return nil, e
	}
	out := fields{"day": in.Day, "today": today, "health": a.App == "health", "quiet": quietHoursActive(now, p)}
	extra := 0.
	if lg.Team == "study" && (in.Tab != "moments" && in.Tab != "map" && in.Tab != "wrapped" || in.Action == "hide" || in.Action == "memory") {
		metrics, err := s.lifeMeasurements(a, lg, now, lg.Team)
		if err != nil {
			return nil, err
		}
		extra = metrics.extraTeam(lg, today)
	}
	save := func() error {
		data, err := json.Marshal(lg)
		if err != nil {
			return err
		}
		if string(item.Data) != string(data) {
			if _, err = a.save(item, lg); err != nil {
				return err
			}
		}
		if lg.Team == "" && in.Action != "team" {
			return nil
		}
		contribution, e := a.personal("life-contribution", "v1")
		if e != nil {
			return e
		}
		if lg.Team == "" {
			if contribution.Version > 0 {
				return a.erase(contribution.ID, contribution.Version)
			}
			return nil
		}
		c := lifeShare(lg, today)
		c.Amount += extra
		var old lifeContribution
		if contribution.Version > 0 && json.Unmarshal(contribution.Data, &old) == nil && old == c {
			return nil
		}
		_, err = a.save(contribution, c)
		return err
	}
	if in.Tab == "moments" || in.Tab == "map" || in.Tab == "wrapped" {
		if a.App != "daily" {
			return nil, forbidden
		}
		if e = s.lifeMoments(a, r, day, lg, in, out); e != nil {
			return nil, e
		}
		if in.Action == "hide" || in.Action == "memory" {
			if e = save(); e != nil {
				return nil, e
			}
		}
		return out, nil
	}
	if in.Tab == "profile" {
		if e = s.lifeProfile(a, lg, today, out); e != nil {
			return nil, e
		}
		metrics, err := s.lifeMeasurements(a, lg, now, "profile")
		if err != nil {
			return nil, err
		}
		out["panels"] = append(out["panels"].([]*lifePanel), metrics.records(now))
		if in.Action == "pin" || in.Action == "theme" {
			if e = save(); e != nil {
				return nil, e
			}
		}
		return out, nil
	}
	quality := qualityData{}
	since := now.AddDate(0, 0, -14).UnixMilli()
	var days []healthDay
	targets := map[string]float64{}
	var focus focusState
	if m, ok, err := s.wellbeingSource(a, "mind", true); err != nil {
		return nil, err
	} else if ok {
		focus, e = wellbeingFocus(m)
		if e != nil {
			return nil, e
		}
		if focus.active() {
			out["quiet"] = true
		}
	}
	if a.App == "health" {
		data, err := s.healthPeriod(a, healthInput{Day: today, Zone: loc.String(), Days: 42})
		if err != nil {
			return nil, err
		}
		raw := data.(fields)
		days = raw["days"].([]healthDay)
		targets = raw["targets"].(map[string]float64)
		idx := lifeDayValues(days)
		if in.Tab == "quality" {
			quality.health(raw["entries"].([]healthRow), since, now.UnixMilli())
		}
		for _, v := range raw["entries"].([]healthRow) {
			if v.Entry.Type == "workout" && v.Entry.At.In(loc).Hour() < 12 {
				if d := idx[lifeKey(v.Entry.At.In(loc))]; d != nil {
					d["morning exercise"] += v.Entry.End.Sub(v.Entry.At).Minutes()
				}
			}
			if v.Entry.Type == "meal" {
				if d := idx[lifeKey(v.Entry.At.In(loc))]; d != nil {
					d["meals"]++
				}
			}
		}
		if d, ok, err := s.wellbeingSource(a, "daily", true); err != nil {
			return nil, err
		} else if ok {
			kinds := []string{"completion"}
			if in.Tab == "quality" {
				kinds = append(kinds, "measurement", "activity", "sleep")
			}
			items, r, err := wellbeingCalendar(d, kinds, false)
			if err != nil {
				return nil, err
			}
			if in.Tab == "quality" {
				quality.daily(items, r, since, now.UnixMilli())
			}
			for _, v := range r {
				if v.Kind != "completion" {
					continue
				}
				at := time.UnixMilli(v.End).In(loc)
				if n := idx[lifeKey(at)]; n != nil && at.Hour() >= 19 {
					n["windDown"]++
				}
			}
		}
	} else {
		items, records, err := wellbeingCalendar(a, strings.Fields("preferences usage browser timeline work event appointment shift block plan task completion place budget classification"), true)
		if err != nil {
			return nil, err
		}
		date := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)
		report := dailyReport(date, 42, records, nil, nil, focus, nil, items)
		for _, d := range report["days"].([]dailyDay) {
			days = append(days, healthDay{Day: d.Day, Values: d.Values})
		}
		lifeAddTasks(days, items, records, focus, loc)
		if in.Tab == "quality" {
			quality.daily(items, records, since, now.UnixMilli())
		}
		gap, next := lifeFree(now, records)
		out["minutes"], out["next"] = gap, next
		if in.Tab == "progress" {
			picks, err := s.lifeFits(a, gap, items, records, now)
			if err != nil {
				return nil, err
			}
			out["picks"] = picks
		}
	}
	if len(days) == 0 {
		return nil, bad("No days available")
	}
	if in.Action == "challenge" && in.Metric != "" {
		if a.App == "health" && !slices.Contains([]string{"steps", "meditation"}, in.Metric) || a.App == "daily" && !slices.Contains([]string{"completed", "screen", "focus"}, in.Metric) {
			return nil, bad("Choose a habit in this app")
		}
	}
	if in.Tab == "quality" {
		for _, h := range focus.History {
			if h.At >= since && a.App == "daily" {
				quality.record("focus", "Focus timer", h.At-int64(h.Minutes)*60000, h.At, h.At, float64(h.Minutes))
			}
		}
		out["panels"] = lifeQuality(quality, days, now, a.App == "health")
	}
	missions := lifeScores(a.App, days, targets, &lg, today)
	q := lg.Challenge
	if q.Start != "" {
		n, _, _, _ := lifeQuestInfo(q, days, today)
		if n >= q.Target {
			key := lifeShift(q.Start, q.Days-1)
			if key > today {
				key = today
			}
			// One completion per challenge, even after additional days sync.
			if !strings.HasPrefix(q.Question, "earned/") {
				d := lg.Days[key]
				d.Bonus = max(d.Bonus, 100)
				lg.Days[key] = d
				lg.Challenge.Question = "earned/" + q.Start
			}
		}
	}
	if lg.Mode == "Vacation" || lg.Mode == "Light week" {
		d := lg.Days[today]
		d.Pause = true
		lg.Days[today] = d
	}
	xp, month, active, streak, km, skill := lifeSummary(lg, today)
	out["missions"] = missions
	if in.Tab == "" || in.Tab == "progress" {
		if err := trialCard(a, out, days, today); err != nil {
			return nil, err
		}
	}
	out["xp"] = xp
	out["month"] = month
	out["active"] = active
	out["streak"] = streak
	out["goal"] = lg.Goal
	out["mode"] = lg.Mode
	out["theme"] = lg.Theme
	out["earned"] = lg.Days[today].xp()
	if lg.Season == "On" {
		for i, n := range []int{150, 500, 1000} {
			if lifeUnlock(lg, n) {
				out["reward"] = []string{"Aurora", "Sunset", "Ocean"}[i]
			}
		}
	}
	out["hint"] = "Pick one small win today."
	if streak >= 3 && lg.Goal < 7 {
		out["hint"] = fmt.Sprintf("Three consistent weeks. Try %d days if it fits.", lg.Goal+1)
	} else if lg.Mode != "Standard" {
		out["hint"] = "Your lighter pace is active through " + lg.Until + "."
	}
	// Keep the home card small. Load cross-app detail only on a direct visit.
	if in.Tab == "progress" || in.Tab == "challenges" {
		panels, err := lifePanels(a, lg, days, today, now, km, month, skill, extra)
		if err != nil {
			return nil, err
		}
		out["panels"] = panels
	} else if in.Tab == "recap" || in.Tab == "lab" {
		if in.Tab == "lab" {
			if a.App == "daily" {
				_, config, err := getCoach(a)
				if err != nil {
					return nil, err
				}
				if config["share"] == "yes" {
					if b, ok, err := s.wellbeingSource(a, "health", true); err != nil {
						return nil, err
					} else if ok {
						data, err := s.healthPeriod(b, healthInput{Day: today, Zone: loc.String(), Days: 42})
						if err != nil {
							return nil, err
						}
						v := data.(fields)
						idx := lifeDayValues(days)
						for _, d := range v["days"].([]healthDay) {
							if target := idx[d.Day]; target != nil {
								for _, k := range []string{"sleep", "exercise", "protein", "water", "mood", "steps", "kcal", "energy", "meditation"} {
									if n, ok := d.Values[k]; ok {
										target[k] = n
									}
								}
							}
						}
						for _, x := range v["entries"].([]healthRow) {
							if x.Entry.Type == "workout" && x.Entry.At.In(loc).Hour() < 12 {
								if target := idx[lifeKey(x.Entry.At.In(loc))]; target != nil {
									target["morning exercise"] += x.Entry.End.Sub(x.Entry.At).Minutes()
								}
							}
						}
					}
				}
			}
			idx := lifeDayValues(days)
			for _, round := range focus.History {
				at := time.UnixMilli(round.At).In(loc)
				if target := idx[lifeKey(at)]; target != nil && target["focus"] > 0 {
					if at.Hour() >= 12 && at.Hour() < 18 {
						target["afternoon focus"] += float64(round.Minutes)
					}
					target["rounds"]++
					target["session length"] = target["focus"] / target["rounds"]
				}
			}
		}
		panels := lifeReview(lg, days, today, in.Tab)
		if in.Tab == "recap" {
			metrics, err := s.lifeMeasurements(a, lg, now, "recap")
			if err != nil {
				return nil, err
			}
			panels = append([]*lifePanel{metrics.recap(lg, today)}, panels...)
		}
		out["panels"] = panels
	}
	if e = save(); e != nil {
		return nil, e
	}
	return out, nil
}
func lifeFree(now time.Time, records []dailyRecord) (int, string) {
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	start := now.UnixMilli()
	gap := 60
	next := ""
	for _, r := range records {
		if !slices.Contains([]string{"event", "appointment", "shift", "block"}, r.Kind) || r.Done {
			continue
		}
		from, to, ok := dailyOccurs(r, today)
		if !ok || to <= start {
			continue
		}
		n := max(0, int((from-start)/60000)-max(5, r.Before))
		if n < gap {
			gap = n
			next = r.Title
		}
	}
	return gap, next
}

func lifePanels(a appRequest, lg lifeLog, days []healthDay, today string, now time.Time, km float64, month int, skill [6]int, extra float64) ([]*lifePanel, error) {
	health := a.App == "health"
	skills := panel("Your skills", "Each 100 XP unlocks another skill level.")
	activity := []string{"Focus sessions", "Priority tasks", "Planning ahead", "Scheduled breaks", "Complete your priorities", "Finishing work on time"}
	if health {
		activity = []string{"Walking goals", "Workouts", "Meal logging and targets", "Hydration goals", "Evening routines and recovery", "Meditation"}
	}
	for i, name := range lifeSkills[a.App] {
		n := skill[i]
		skills.row(name+" · Lv "+fmt.Sprint(1+n/100), fmt.Sprintf("%s · %d XP", activity[i], n), lifeBar(float64(n%100), 100))
	}
	pace := panel("Your pace", "Choose active days per week. Recovery, light and vacation weeks protect your streak. Change pace at any time.")
	for _, m := range []string{"Standard", "Light week", "Recovery", "Vacation"} {
		pace.row(m, map[bool]string{true: "Active", false: "Choose pace"}[m == lg.Mode], lifeAction("mode", m))
	}
	pace.row("Weekly goal", fmt.Sprintf("%d active days", lg.Goal), lifeAction("goal", fmt.Sprint(lg.Goal)))
	sets := []string{"focus", "completed", "screen"}
	if health {
		sets = []string{"steps", "meditation"}
	}
	quests := panel("Try a challenge", "Build a habit over seven days. Adjust the target to suit you. Only one challenge runs at a time.")
	if q := lg.Challenge; q.Start != "" {
		n, obs, _, _ := lifeQuestInfo(q, days, today)
		status := fmt.Sprintf("%d / %d days · %d observed · through %s", n, q.Target, obs, lifeShift(q.Start, q.Days-1))
		if strings.HasPrefix(q.Question, "earned/") {
			status = "Completed · 100 XP earned"
		} else if today >= lifeShift(q.Start, q.Days) {
			status = "Finished · choose another when ready"
		}
		quests.row("Your challenge · "+lifeTarget(q.Metric, q.Threshold), status, lifeBar(float64(n), float64(q.Target)))
		quests.row("Dismiss challenge", "Keep previously earned XP", lifeAction("challenge", ""))
	}
	for _, k := range sets {
		sum, n, _ := lifeStats(days, k, lifeShift(today, -7), lifeShift(today, -1))
		if n == 0 && k == "screen" {
			continue
		}
		avg := sum / float64(max(1, n))
		target := math.Max(1, math.Round(avg))
		switch k {
		case "focus":
			target = max(10, target)
		case "steps":
			if n == 0 {
				target = 1000
			}
		case "screen":
			target = max(1, target-15)
		case "meditation":
			target = max(3, target)
		}
		base := "Set a comfortable starting point"
		if n > 0 {
			base = fmt.Sprintf("Recent average %s%s · %d days recorded", lifeNum(avg), lifeUnit(k), n)
		}
		quests.row(lifeTarget(k, target), base+" · +100 XP", lifeAction("challenge", k), fields{"threshold": target, "goal": min(lg.Goal, 5)})
	}
	season := panel("Monthly season", "Optional cosmetics. Unlocks stay with you after the season ends.")
	themes := []string{"Fresh Beginnings", "Consistency", "Momentum", "Endurance", "Discovery", "Rhythm", "Balance", "Exploration", "Curiosity", "Resilience", "Reflection", "Celebration"}
	if lg.Season == "On" {
		season.row(themes[int(now.Month())-1], fmt.Sprintf("%d XP this month", month), lifeBar(float64(month), 1000))
		for i, label := range []string{"Aurora", "Sunset", "Ocean"} {
			amount := []int{150, 500, 1000}[i]
			open := lifeUnlock(lg, amount)
			if open {
				season.row(label, "Apply earned color and frame", lifeAction("theme", label))
			} else {
				season.row(label, fmt.Sprintf("Earn %d XP in one month", amount))
			}
		}
		season.row("Original colors", "Reset your frame", lifeAction("theme", "Default"))
	}
	season.row(map[bool]string{true: "Pause seasons", false: "Enable seasons"}[lg.Season == "On"], "Your progress stays with you", lifeAction("season", ""))
	team := panel("Together", "Only your opt-in contribution counts. Household members see a combined total, never route or task details. Contributions start when you join.")

	goals := []struct {
		kind, label, unit string
		goal              float64
	}{{"focus", "Focus sessions", " sessions", 100}, {"study", "Academy sessions", " sessions", 50}, {"walk", "Walking expedition", " km", 100}}
	team.Note = "One active goal here. Share a monthly total starting on your join date. Changing goals removes your previous contribution. No names, titles or private details."
	for _, g := range goals {
		if (g.kind == "walk") != health {
			continue
		}
		if lg.Team == g.kind {
			n, e := lifeTeam(a, lg, today, extra)
			if e != nil {
				return nil, e
			}
			team.row(g.label, lifeNum(n)+" / "+lifeNum(g.goal)+g.unit+" this month", lifeBar(n, g.goal))
			team.row("Leave shared goal", "Remove your contribution", lifeAction("team", ""))
		} else if !a.Restricted {
			label := "Join " + g.label
			if lg.Team != "" {
				label = "Switch to " + g.label
			}
			team.row(label, "Together · "+lifeNum(g.goal)+g.unit+" this month", lifeAction("team", g.kind))
		}
	}
	if lg.Team == "study" {
		team.row("Open Academy", "Complete study sessions to contribute.", fields{"app": "learning"})
	}
	if a.Restricted && lg.Team == "" {
		team.row("Group goals unavailable", "This profile uses private progress only.")
	}
	result := []*lifePanel{quests, skills, pace, season, team}
	if health {
		result = append([]*lifePanel{lifeTrip(lg, km)}, result...)
	}
	return result, nil
}
func lifeUnlock(l lifeLog, threshold int) bool {
	byMonth := map[string]int{}
	for k, v := range l.Days {
		byMonth[k[:7]] += v.xp()
		if byMonth[k[:7]] >= threshold {
			return true
		}
	}
	return false
}
func lifeTarget(k string, n float64) string {
	if k == "screen" {
		return "Keep screen time within " + lifeNum(n) + " min"
	}
	return k + " · " + lifeNum(n) + lifeUnit(k)
}

type lifeContribution struct {
	Team, Month string
	Amount      float64
}

func lifeShare(l lifeLog, today string) lifeContribution {
	c := lifeContribution{Team: l.Team, Month: today[:7]}
	if l.Joined == "" || l.Team == "" {
		return c
	}
	for day, s := range l.Days {
		if day[:7] == c.Month && day >= l.Joined && day <= today {
			if l.Team == "walk" {
				c.Amount += s.KM
			} else if l.Team == "focus" {
				c.Amount += float64(s.Sessions)
			}
		}
	}
	return c
}
func lifeTeam(a appRequest, lg lifeLog, today string, extra float64) (float64, error) {
	n := lifeShare(lg, today).Amount + extra
	deps := append([]string{a.App}, map[string][]string{"study": {"learning"}, "focus": {"daily"}, "walk": {"health"}}[lg.Team]...)
	// Explicit opt-in, active members only. Never send individual scores or identities.
	rows, e := a.tx.QueryContext(a.ctx, `SELECT i.id,i.owner,i.payload FROM lifeos_item i JOIN members m ON m.id=i.owner AND m.active
 LEFT JOIN lifeos_app_policy p ON p.member=m.id AND p.app=i.app LEFT JOIN lifeos_access l ON l.member=m.id
 WHERE i.app=$1 AND i.kind='life-contribution' AND i.parent='v1' AND i.owner<>$2 AND i.audience='private'
 AND NOT coalesce(l.restricted,false) AND (m.role='owner' OR coalesce(p.enabled,true))
 AND NOT EXISTS (SELECT FROM lifeos_app_lock k WHERE k.member=i.owner AND k.app=ANY($3::text[]))
 AND NOT EXISTS (SELECT FROM lifeos_app_policy z WHERE z.member=i.owner AND z.app=ANY($3::text[]) AND NOT z.enabled)`, a.App, a.ID, deps)
	if e != nil {
		return 0, e
	}
	defer rows.Close()
	for rows.Next() {
		var id, owner string
		var payload []byte
		if e = rows.Scan(&id, &owner, &payload); e != nil {
			return 0, e
		}
		raw, err := appSeal(a.App, owner, "item/"+id+"/life-contribution", payload, false)
		if err != nil {
			return 0, err
		}
		var l lifeContribution
		if err = json.Unmarshal(raw, &l); err != nil {
			return 0, err
		}
		if l.Team == lg.Team && l.Month == today[:7] {
			n += l.Amount
		}
	}
	return n, rows.Err()
}
func lifeTrip(l lifeLog, km float64) *lifePanel {
	card := panel("Walking expeditions", "Recorded walking distance, or an estimate using 0.72 m per step. These virtual itineraries use rounded challenge distances.")
	lengths := []float64{220, 6650, 3900, 3000, 40075, 6400}
	cards := [][]string{
		{"Giza · The Great Pyramid was built on the western bank of the Nile.", "Wadi El Natrun · Salt lakes gave the valley its name.", "Alexandria · A Mediterranean port founded by Alexander the Great."},
		{"Lake Victoria · The White Nile basin spans several countries.", "Khartoum · The White and Blue Nile meet here.", "The Nile Delta · Two main branches enter the Mediterranean."},
		{"Lisbon · The Tagus meets the Atlantic.", "The Alps · Glaciers sculpted these valleys.", "Vienna · The Danube flows through four European capitals."},
		{"Kyushu · Volcanic peaks shape the southern island.", "Kyoto · Japan’s imperial capital for over a millennium.", "Hokkaido · Japan’s northernmost main island."},
		{"Quito · Ecuador’s capital sits near the equator.", "Singapore · An island city-state near the equator.", "Equator · Earth is wider at the equator than at the poles."},
		{"Xi’an · The eastern gateway to overland trade.", "Samarkand · A crossroads of ancient trade routes.", "Istanbul · The Bosphorus separates Europe and Asia."},
	}
	if i := slices.Index(lifeRoutes, l.Route); i >= 0 {
		length := lengths[i]
		card.row(l.Route, lifeNum(km)+" / "+lifeNum(length)+" km", lifeBar(km, length))
		for n, f := range cards[i] {
			at := []float64{0, length / 2, length}[n]
			if km >= at {
				card.row(fmt.Sprintf("Postcard %d", n+1), f, fields{"app": "hobbies"})
			} else {
				card.row("Next landmark", "Unlock at "+lifeNum(at)+" km")
			}
		}
		card.row("Leave expedition", "Distance is retained", lifeAction("route", ""))
	}
	for i, v := range lifeRoutes {
		if l.Route != v {
			card.row(v, lifeNum(lengths[i])+" km · choose route", lifeAction("route", v))
		}
	}
	return card
}
