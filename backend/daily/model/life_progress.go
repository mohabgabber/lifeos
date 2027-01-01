package model

import (
	"encoding/json"
	"fmt"
	"lifeos/backend/internal/platform"
	"math"
	"slices"
	"strings"
	"time"
)

// Each source keeps its own encrypted, private ledger. We never persist a copy
// of another app's history. Duplicate snapshots replace a date rather than add XP.
type LifeLog struct {
	Days                                         map[string]LifeScore
	Goal                                         int
	Mode, Until, Route, Team, Season, Pin, Theme string
	Joined                                       string
	Reviews                                      map[string]bool
	Challenge, Experiment                        LifeQuest
	Memories                                     map[string]lifeMemory
	Hidden                                       []string
}

type LifeScore struct {
	ExperimentXP         int
	Skills               [6]int
	Bonus, Sessions      int
	KM                   float64
	Rest, Pause, Morning bool
}

func (d LifeScore) Xp() int {
	n := d.Bonus + d.ExperimentXP
	for _, s := range d.Skills {
		n += s
	}
	return n
}

type LifeQuest struct {
	Metric, Outcome, Start, Question string
	Threshold                        float64
	Target, Days                     int
}

type lifeMemory struct {
	Place, Country, Text, Photo string
	Attached                    bool
}

type LifeInput struct {
	Trial                                                                       *TrialCommand
	Attachment                                                                  string
	RemoveAttachment                                                            bool
	Zone, Action, Value, Day, Tab, Metric, Outcome, Text, Place, Country, Photo string
	Goal, Days                                                                  int
	Threshold                                                                   float64
}

type LifePanel struct {
	Title string            `json:"title"`
	Note  string            `json:"note,omitempty"`
	Rows  []platform.Fields `json:"rows"`
}

func Panel(title, note string) *LifePanel {
	return &LifePanel{Title: title, Note: note, Rows: []platform.Fields{}}
}

func (p *LifePanel) Row(title, text string, extras ...platform.Fields) {
	r := platform.Fields{"title": title, "text": text}
	for _, v := range extras {
		for k, b := range v {
			r[k] = b
		}
	}
	p.Rows = append(p.Rows, r)
}

func LifeAction(op, value string) platform.Fields { return platform.Fields{"op": op, "value": value} }

func LifeBar(at, maxValue float64) platform.Fields {
	return platform.Fields{"progress": min(1.0, max(0.0, at/max(1.0, maxValue)))}
}

func LifeNum(v float64) string { return fmt.Sprintf("%g", math.Round(v*10)/10) }

func LifeKey(t time.Time) string { return t.Format(time.DateOnly) }

func LifeShift(key string, n int) string {
	d, _ := time.Parse(time.DateOnly, key)
	return LifeKey(d.AddDate(0, 0, n))
}

var LifeSkills = map[string][]string{
	"health": {"Endurance", "Strength", "Nutrition", "Hydration", "Recovery", "Mindfulness"},
	"daily":  {"Concentration", "Organization", "Consistency", "Time management", "Discipline", "Digital wellbeing"},
}

var LifeSources = []string{"daily", "health", "music", "cinema", "learning", "finance", "projects", "hobbies", "routes"}

var lifeRoutes = []string{"Cairo to Alexandria", "The Nile", "Across Europe", "Around Japan", "Around the world", "Silk Road"}

var lifeMetrics = []string{"focus", "completed", "screen", "steps", "water", "exercise", "sleep", "meditation", "mood", "work", "planned", "protein", "kcal", "energy", "night", "switches", "Walking km", "social", "morning exercise", "afternoon focus", "session length"}

func LifeUnit(key string) string {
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

func LifeRead(a platform.AppRequest) (platform.AppItem, LifeLog, error) {
	row, err := a.Personal("life-progress", "v1")
	lg := LifeLog{Reviews: map[string]bool{}, Goal: 4, Mode: "Standard", Days: map[string]LifeScore{}, Memories: map[string]lifeMemory{}, Season: "On", Theme: "Default"}
	if err == nil && row.Version > 0 {
		err = json.Unmarshal(row.Data, &lg)
	}
	return row, lg, err
}

func LifeApply(l *LifeLog, in LifeInput, now time.Time) error {
	today := LifeKey(now)
	switch in.Action {
	case "", "view":
	case "goal":
		if in.Goal < 1 || in.Goal > 7 {
			return platform.Bad("Choose 1 to 7 active days")
		}
		l.Goal = in.Goal
	case "mode":
		if !slices.Contains([]string{"Standard", "Light week", "Recovery", "Vacation"}, in.Value) {
			return platform.Bad("Invalid pace")
		}
		l.Mode = in.Value
		l.Until = LifeShift(today, 6)
	case "route":
		if in.Value != "" && !slices.Contains(lifeRoutes, in.Value) {
			return platform.Bad("Unknown route")
		}
		l.Route = in.Value
	case "review":
		if l.Reviews == nil {
			l.Reviews = map[string]bool{}
		}
		l.Reviews[LifeWeek(today)] = true
	case "theme":
		threshold := map[string]int{"Aurora": 150, "Sunset": 500, "Ocean": 1000}[in.Value]
		if threshold > 0 && !LifeUnlock(*l, threshold) {
			return platform.Bad("Unlock this theme first")
		}
		if !slices.Contains([]string{"Default", "Aurora", "Sunset", "Ocean"}, in.Value) {
			return platform.Bad("Choose a theme")
		}
		l.Theme = in.Value
	case "pin":
		if len(in.Value) > 80 {
			return platform.Bad("Choose a badge")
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
			return platform.Bad("Choose a group goal")
		}
		if l.Team != in.Value {
			l.Joined = today
		}
		l.Team = in.Value
	case "hide":
		if !slices.Contains(LifeSources, in.Value) {
			return platform.Bad("Unknown source")
		}
		if n := slices.Index(l.Hidden, in.Value); n >= 0 {
			l.Hidden = slices.Delete(l.Hidden, n, n+1)
		} else {
			l.Hidden = append(l.Hidden, in.Value)
		}
	case "memory":
		if _, e := time.Parse(time.DateOnly, in.Day); e != nil || in.Day > today || len(in.Text) > 1200 || len(in.Place) > 100 || len(in.Country) > 100 || len(in.Photo) > 512 {
			return platform.Bad("Check the date or shorten the memory")
		}
		if in.Photo != "" && !strings.HasPrefix(in.Photo, "https://") {
			return platform.Bad("Use an HTTPS photo link")
		}
		attached := (l.Memories[in.Day].Attached && !in.RemoveAttachment) || in.Attachment != ""
		if !attached && in.Text == "" && in.Place == "" && in.Country == "" && in.Photo == "" {
			delete(l.Memories, in.Day)
		} else {
			l.Memories[in.Day] = lifeMemory{in.Place, in.Country, in.Text, in.Photo, attached}
		}
	case "challenge", "experiment":
		q := LifeQuest{}
		if in.Metric != "" {
			if !slices.Contains(lifeMetrics, in.Metric) || in.Threshold <= 0 || in.Threshold > 1000000 || in.Goal < 1 || in.Goal > 7 || in.Days < 7 || in.Days > 42 || len(in.Text) > 140 {
				return platform.Bad("Choose a metric, threshold and 7–42 days")
			}
			if in.Action == "experiment" && (!slices.Contains(lifeMetrics, in.Outcome) || in.Metric == in.Outcome) {
				return platform.Bad("Choose two different measures")
			}
			q = LifeQuest{in.Metric, in.Outcome, today, in.Text, in.Threshold, in.Goal, in.Days}
		}
		if in.Action == "experiment" {
			l.Experiment = q
		} else {
			if in.Metric != "" && !slices.Contains([]string{"focus", "completed", "screen", "steps", "meditation"}, in.Metric) {
				return platform.Bad("Choose a supported habit")
			}
			q.Question = ""
			l.Challenge = q
		}
	default:
		return platform.Bad("Unknown progress action")
	}
	return nil
}

func LifeWeek(key string) string {
	d, _ := time.Parse(time.DateOnly, key)
	return LifeShift(key, -(int(d.Weekday())+6)%7)
}

func LifeSummary(l LifeLog, today string) (xp, month, active, streak int, km float64, skills [6]int) {
	counts := map[string]int{}
	rest := map[string]bool{}
	for day, score := range l.Days {
		if day > today {
			continue
		}
		n := score.Xp()
		xp += n
		km += score.KM
		if day[:7] == today[:7] {
			month += n
		}
		for i, v := range score.Skills {
			skills[i] += v
		}
		week := LifeWeek(day)
		if n > 0 {
			counts[week]++
		}
		if score.Rest || score.Pause {
			rest[week] = true
		}
	}
	week := LifeWeek(today)
	active = counts[week]
	for i := 0; i < len(counts)+len(rest)+2; i++ {
		key := LifeShift(week, -7*i)
		if counts[key] >= l.Goal {
			streak++
		} else if !rest[key] && i > 0 {
			break
		}
	}
	return
}

func LifeUnlock(l LifeLog, threshold int) bool {
	byMonth := map[string]int{}
	for k, v := range l.Days {
		byMonth[k[:7]] += v.Xp()
		if byMonth[k[:7]] >= threshold {
			return true
		}
	}
	return false
}

func LifeTarget(k string, n float64) string {
	if k == "screen" {
		return "Keep screen time within " + LifeNum(n) + " min"
	}
	return k + " · " + LifeNum(n) + LifeUnit(k)
}

type LifeContribution struct {
	Team, Month string
	Amount      float64
}

func LifeShare(l LifeLog, today string) LifeContribution {
	c := LifeContribution{Team: l.Team, Month: today[:7]}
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

func LifeTeam(a platform.AppRequest, lg LifeLog, today string, extra float64) (float64, error) {
	n := LifeShare(lg, today).Amount + extra
	deps := append([]string{a.App}, map[string][]string{"study": {"learning"}, "focus": {"daily"}, "walk": {"health"}}[lg.Team]...)
	// Explicit opt-in, active members only. Never send individual scores or identities.
	rows, e := a.Tx.QueryContext(a.Ctx, `SELECT i.id,i.owner,i.payload FROM lifeos_item i JOIN members m ON m.id=i.owner AND m.active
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
		raw, err := platform.AppSeal(a.App, owner, "item/"+id+"/life-contribution", payload, false)
		if err != nil {
			return 0, err
		}
		var l LifeContribution
		if err = json.Unmarshal(raw, &l); err != nil {
			return 0, err
		}
		if l.Team == lg.Team && l.Month == today[:7] {
			n += l.Amount
		}
	}
	return n, rows.Err()
}

func LifeTrip(l LifeLog, km float64) *LifePanel {
	card := Panel("Walking expeditions", "Recorded walking distance, or an estimate using 0.72 m per step. These virtual itineraries use rounded challenge distances.")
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
		card.Row(l.Route, LifeNum(km)+" / "+LifeNum(length)+" km", LifeBar(km, length))
		for n, f := range cards[i] {
			at := []float64{0, length / 2, length}[n]
			if km >= at {
				card.Row(fmt.Sprintf("Postcard %d", n+1), f, platform.Fields{"app": "hobbies"})
			} else {
				card.Row("Next landmark", "Unlock at "+LifeNum(at)+" km")
			}
		}
		card.Row("Leave expedition", "Distance is retained", LifeAction("route", ""))
	}
	for i, v := range lifeRoutes {
		if l.Route != v {
			card.Row(v, LifeNum(lengths[i])+" km · choose route", LifeAction("route", v))
		}
	}
	return card
}
