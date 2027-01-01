package model

import (
	"lifeos/backend/internal/platform"
	"slices"
	"strings"
	"time"
)

type liveWorkout struct {
	Device   string       `json:"device,omitempty"`
	ID       string       `json:"id"`
	Name     string       `json:"name"`
	Zone     string       `json:"zone"`
	Started  int64        `json:"started"`
	Rest     int64        `json:"rest"`
	Sets     []WorkoutSet `json:"sets"`
	Distance float64      `json:"distance"`
}

type mealSlot struct {
	ID     string `json:"id"`
	Day    string `json:"day"`
	Label  string `json:"label"`
	Recipe string `json:"recipe"`
}

type HealthPlanner struct {
	Workout *liveWorkout `json:"workout"`
	Meals   []mealSlot   `json:"meals"`
	Checked []string     `json:"checked"`
}

type HealthPlanCommand struct {
	Op       string     `json:"op"`
	Version  int        `json:"version"`
	ID       string     `json:"id"`
	Name     string     `json:"name"`
	Zone     string     `json:"zone"`
	Day      string     `json:"day"`
	Recipe   string     `json:"recipe"`
	Set      WorkoutSet `json:"set"`
	Seconds  int        `json:"seconds"`
	Distance float64    `json:"distance"`
}

func (p *HealthPlanner) Move(in HealthPlanCommand, now time.Time) (*HealthEntry, error) {
	w := p.Workout
	switch in.Op {
	case "start":
		if w != nil {
			return nil, platform.Bad("Finish the current workout first")
		}
		name := strings.TrimSpace(in.Name)
		if name == "" || len(name) > 180 {
			return nil, platform.Bad("Name the workout")
		}
		if _, e := time.LoadLocation(in.Zone); e != nil || in.Zone == "" || in.Zone == "Local" {
			return nil, platform.Bad("Choose a time zone")
		}
		p.Workout = &liveWorkout{ID: platform.RandomID(), Name: name, Zone: in.Zone, Started: now.UnixMilli(), Sets: []WorkoutSet{}}
	case "set", "undo", "skip", "finish", "discard":
		if w == nil || w.ID != in.ID {
			return nil, platform.Bad("Reload your active workout")
		}
		switch in.Op {
		case "set":
			in.Set.Exercise = strings.TrimSpace(in.Set.Exercise)
			if len(w.Sets) >= 250 || in.Set.Exercise == "" || len(in.Set.Exercise) > 160 || in.Set.Reps < 1 || in.Set.Reps > 100000 || in.Set.Load < 0 || in.Set.Load > 100000 || in.Seconds < 0 || in.Seconds > 3600 {
				return nil, platform.Bad("Check the exercise, repetitions, weight and rest duration")
			}
			w.Sets = append(w.Sets, in.Set)
			w.Rest = now.Add(time.Duration(in.Seconds) * time.Second).UnixMilli()
		case "undo":
			if len(w.Sets) > 0 {
				w.Sets = w.Sets[:len(w.Sets)-1]
			}
			w.Rest = 0
		case "skip":
			w.Rest = 0
		case "finish":
			v := HealthEntry{External: "gym/" + w.ID, Name: w.Name, Source: "manual", Sets: w.Sets, Type: "workout", Zone: w.Zone, At: time.UnixMilli(w.Started), End: now, Distance: in.Distance}
			if e := v.Validate(); e != nil {
				return nil, e
			}
			p.Workout = nil
			return &v, nil
		case "discard":
			p.Workout = nil
		}
	case "plan":
		if _, e := time.Parse(time.DateOnly, in.Day); e != nil || in.Recipe == "" || len(in.Recipe) > 180 || len(in.Name) > 200 || len(p.Meals) >= 150 {
			return nil, platform.Bad("Check meal date, name and recipe. Remove old plans when the list is full.")
		}
		p.Meals = append(p.Meals, mealSlot{platform.RandomID(), in.Day, in.Name, in.Recipe})
		slices.SortStableFunc(p.Meals, func(a, b mealSlot) int { return strings.Compare(a.Day, b.Day) })
		p.Checked = nil
	case "remove":
		p.Meals = slices.DeleteFunc(p.Meals, func(slot mealSlot) bool { return slot.ID == in.ID })
		p.Checked = nil
	case "check":
		if in.Name == "" || len(in.Name) > 512 {
			return nil, platform.Bad("Select a grocery item")
		}
		if slices.Contains(p.Checked, in.Name) {
			p.Checked = slices.DeleteFunc(p.Checked, func(s string) bool { return s == in.Name })
		} else if len(p.Checked) < 2000 {
			p.Checked = append(p.Checked, in.Name)
		}
	default:
		return nil, platform.Bad("Select a workout or meal action")
	}
	return nil, nil
}
