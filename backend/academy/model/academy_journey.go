package model

import (
	"lifeos/backend/internal/platform"
	"strconv"
	"time"
)

// Award only from successful study mutations. Store no titles, answers or notes.
// The personal row lock serializes concurrent devices and shares the study transaction.
type AcademyJourney struct {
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

type AcademyPrefs struct {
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

var StudyMissions = []academyMission{
	{"lesson", "Finish a lesson", "Courses", 20, 12, 1},
	{"review", "Recall five due or new cards", "Flashcards", 3, 40, 5},
	{"quiz", "Solve a new quiz question independently", "Courses", 25, 4, 1},
	{"research", "Capture a research note", "Research", 8, 5, 1},
	{"note", "Write a lesson note", "Courses", 5, 5, 1},
	{"path", "Complete a path step", "Paths", 10, 6, 1},
}

func (j *AcademyJourney) Prepare(now time.Time) {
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

func (j *AcademyJourney) Earn(kind, key string, units int) *platform.StudyAward {
	for _, m := range StudyMissions {
		if m.Key != kind {
			continue
		}
		k := platform.Digest(kind + "/" + key)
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
		return &platform.StudyAward{Event: kind, XP: delta, Level: j.XP/200 + 1, Title: title, Major: major, Sound: !j.Quiet, Haptics: !j.NoHaptics, Motion: !j.Still}
	}
	return nil
}
