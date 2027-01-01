package main

import (
	"encoding/json"
	"strconv"
	"time"
)

// Award only from successful study mutations. Store no titles, answers or notes.
// The personal row lock serializes concurrent devices and shares the study transaction.
type academyJourney struct {
	XP        int
	Best      int
	Streak    int
	Last      string
	Weekly    int
	Challenge bool
	Goal      int
	Quiet     bool
	NoHaptics bool
	Still     bool
	Total     map[string]int
	Days      map[string]int
	Today     string
	Counts    map[string]int
	Keys      map[string]bool
}
type studyAward struct {
	Event   string `json:"event,omitempty"`
	XP      int    `json:"xp"`
	Level   int    `json:"level"`
	Title   string `json:"title"`
	Major   bool   `json:"major"`
	Sound   bool   `json:"sound"`
	Haptics bool   `json:"haptics"`
	Motion  bool   `json:"motion"`
}
type academyPrefs struct {
	Weekly    int  `json:"weekly"`
	Challenge bool `json:"challenge"`
	Goal      int  `json:"goal"`
	Sound     bool `json:"sound"`
	Haptics   bool `json:"haptics"`
	Motion    bool `json:"motion"`
}

type academyMission struct {
	Key, Title, Area     string
	Value, Limit, Target int
}

var studyMissions = []academyMission{
	{"lesson", "Finish a lesson", "Courses", 20, 12, 1},
	{"review", "Recall five due or new cards", "Flashcards", 3, 40, 5},
	{"quiz", "Solve a new quiz question independently", "Courses", 25, 4, 1},
	{"research", "Capture a research note", "Research", 8, 5, 1},
	{"note", "Write a lesson note", "Courses", 5, 5, 1},
	{"path", "Complete a path step", "Paths", 10, 6, 1},
}

func (j *academyJourney) prepare(now time.Time) {
	if j.Weekly == 0 {
		j.Weekly = 200
	}
	if j.Goal == 0 {
		j.Goal = 40
	}
	if j.Total == nil {
		j.Total = map[string]int{}
	}
	if j.Days == nil {
		j.Days = map[string]int{}
	}
	today := now.Format(time.DateOnly)
	if j.Today != today || j.Counts == nil {
		j.Today = today
		j.Keys = map[string]bool{}
		j.Counts = map[string]int{}
		for d := range j.Days {
			if d < now.AddDate(0, 0, -34).Format(time.DateOnly) {
				delete(j.Days, d)
			}
		}
	}
	if j.Last < now.AddDate(0, 0, -1).Format(time.DateOnly) {
		j.Streak = 0
	}
}

func (j *academyJourney) earn(kind, key string, units int) *studyAward {
	for _, m := range studyMissions {
		if m.Key != kind {
			continue
		}
		k := digest(kind + "/" + key)
		n := min(units, m.Limit-j.Counts[kind])
		if n <= 0 || j.Keys[k] {
			return nil
		}
		j.Keys[k] = true
		j.Counts[kind] += n
		j.Total[kind] += n
		delta := n * m.Value
		before := j.Days[j.Today]
		level := j.XP/200 + 1
		j.XP += delta
		j.Days[j.Today] += delta
		if j.Last != j.Today {
			j.Last = j.Today
			j.Streak++
			j.Best = max(j.Best, j.Streak)
		}
		title := "Study progress"
		major := false
		switch {
		case level != j.XP/200+1:
			title = "Level " + strconv.Itoa(level+1) + " reached"
			major = true
		case before < j.Goal && before+delta >= j.Goal:
			title = "Daily goal reached"
			major = true
		case j.Counts[kind] >= m.Target && j.Counts[kind]-n < m.Target:
			title = "Mission complete"
			major = true
		case kind == "review" && j.Counts[kind]%5 != 0:
			title = ""
		}
		return &studyAward{kind, delta, j.XP/200 + 1, title, major, !j.Quiet, !j.NoHaptics, !j.Still}
	}
	return nil
}
func (a appRequest) studyProgress() (appItem, academyJourney, time.Time, error) {
	var j academyJourney
	row, err := a.personal("academy-journey", "")
	if err == nil && row.Version != 0 {
		err = json.Unmarshal(row.Data, &j)
	}
	if err != nil {
		return row, j, time.Time{}, err
	}
	_, zone := memberLocalTime(a)
	now := time.Now().In(zone)
	j.prepare(now)
	return row, j, now, nil
}

func (a appRequest) studyReward(kind, key string, units int) (*studyAward, error) {
	if kind == "" || units <= 0 {
		return nil, nil
	}
	if a.App != "learning" {
		if a.Protected || a.Session == "" {
			return nil, nil
		}
		access, err := (&server{}).appPolicy(a.ctx, a.tx, appSession{member: a.member, Session: a.Session, App: "learning"})
		if err != nil {
			return nil, err
		}
		if access.check() != nil {
			return nil, nil
		}
		a.appSession = access
	}
	row, j, _, err := a.studyProgress()
	if err != nil {
		return nil, err
	}
	reward := j.earn(kind, key, units)
	if reward != nil {
		_, err = a.save(row, j)
	}
	return reward, err
}

func (a appRequest) journey(options *academyPrefs) (fields, error) {
	row, j, now, err := a.studyProgress()
	if err != nil {
		return nil, err
	}
	if options != nil {
		if options.Goal < 10 || options.Goal > 200 {
			return nil, bad("Choose a goal between 10 and 200 XP")
		}
		if options.Weekly != 0 {
			if options.Weekly < 10 || options.Weekly > 1400 {
				return nil, bad("Choose a weekly goal between 10 and 1400 XP")
			}
			j.Weekly = options.Weekly
			j.Challenge = options.Challenge
		}
		j.Goal, j.Quiet, j.NoHaptics, j.Still = options.Goal, !options.Sound, !options.Haptics, !options.Motion
		if _, err = a.save(row, j); err != nil {
			return nil, err
		}
	}
	week := []int{}
	for i := 6; i >= 0; i-- {
		week = append(week, j.Days[now.AddDate(0, 0, -i).Format(time.DateOnly)])
	}
	missions := []fields{}
	for _, m := range studyMissions {
		missions = append(missions, fields{"key": m.Key, "area": m.Area, "title": m.Title, "count": j.Counts[m.Key], "target": m.Target, "xp": m.Value * m.Target, "limit": m.Limit, "total": j.Total[m.Key]})
	}
	badges := []fields{}
	for _, b := range []struct {
		name          string
		count, target int
	}{
		{"First steps", j.XP, 1}, {"Three days in a row", j.Best, 3}, {"Lesson explorer", j.Total["lesson"], 10}, {"Card collector", j.Total["review"], 50}, {"Quiz regular", j.Total["quiz"], 5}, {"Field notes", j.Total["research"] + j.Total["note"], 10}, {"Pathfinder", j.Total["path"], 5},
	} {
		badges = append(badges, fields{"title": b.name, "count": b.count, "target": b.target})
	}
	activeDays := 0
	for i := 1; i <= now.Day(); i++ {
		if j.Days[now.AddDate(0, 0, i-now.Day()).Format(time.DateOnly)] > 0 {
			activeDays++
		}
	}
	return fields{"activeDays": activeDays, "welcome": j.Last != "" && j.Streak == 0, "level": j.XP/200 + 1, "xp": j.XP, "today": j.Days[j.Today], "streak": j.Streak, "best": j.Best, "week": week, "missions": missions, "badges": badges, "options": academyPrefs{j.Weekly, j.Challenge, j.Goal, !j.Quiet, !j.NoHaptics, !j.Still}}, nil
}
