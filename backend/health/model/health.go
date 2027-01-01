package model

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"lifeos/backend/internal/platform"
	"maps"
	"math"
	"slices"
	"strings"
	"time"
)

type WorkoutSet struct {
	Exercise string  `json:"exercise"`
	Reps     int     `json:"reps"`
	Load     float64 `json:"load"`
	Unit     string  `json:"unit,omitempty"`
	Effort   int     `json:"effort,omitempty"`
	Warmup   bool    `json:"warmup,omitempty"`
	Timed    bool    `json:"timed,omitempty"`
	Notes    string  `json:"notes,omitempty"`
}

func (w WorkoutSet) validDetails() bool {
	return w.Effort >= 0 && w.Effort <= 10 && (w.Unit == "" || w.Unit == "kg" || w.Unit == "lb") && len(w.Notes) <= 512
}

type HealthEntry struct {
	Kitchen      *KitchenInfo `json:"kitchen,omitempty"`
	ClockSession string       `json:"clockSession,omitempty"`
	Type         string       `json:"type"`
	Name         string       `json:"name"`
	Source       string       `json:"source"`
	External     string       `json:"external"`
	At           time.Time    `json:"at"`
	End          time.Time    `json:"end"`
	Zone         string       `json:"zone"`
	Value        float64      `json:"value"`
	Unit         string       `json:"unit"`
	Mode         string       `json:"mode"`
	Distance     float64      `json:"distance"`
	Energy       float64      `json:"energy"`
	Sets         []WorkoutSet `json:"sets,omitempty"`
	Meal         []FoodPart   `json:"meal,omitempty"`
	Servings     float64      `json:"servings"`
	Barcode      string       `json:"barcode"`
	Signature    []float64    `json:"signature,omitempty"`
	Notes        string       `json:"notes"`
}

type HealthInput struct {
	ID         string             `json:"id"`
	Version    int                `json:"version"`
	Confirm    bool               `json:"confirm"`
	Review     bool               `json:"review"`
	Entry      HealthEntry        `json:"entry"`
	Day        string             `json:"day"`
	Zone       string             `json:"zone"`
	Days       int                `json:"days"`
	Query      string             `json:"query"`
	Goals      map[string]float64 `json:"goals"`
	ClearGoals []string           `json:"clearGoals"`
}

type HealthRow struct {
	ID      string      `json:"id"`
	Version int         `json:"version"`
	Changed time.Time   `json:"changed"`
	Entry   HealthEntry `json:"entry"`
}

var healthTypes = []string{"steps", "water", "weight", "sleep", "body fat", "measurement", "workout", "meal", "routine", "recipe", "custom"}

func (v *HealthEntry) Validate() error {
	if v.ClockSession != "" {
		_, err := hex.DecodeString(v.ClockSession)
		if err != nil || len(v.ClockSession) != 64 || v.Type != "workout" || v.Source != "manual" {
			return platform.Bad("Choose an Exercise timer from Daily")
		}
	}
	v.Name = strings.TrimSpace(v.Name)
	if (v.Type != "pantry" && !slices.Contains(healthTypes, v.Type)) || len(v.Name) > 256 || len(v.Unit) > 48 || len(v.Notes) > 16000 || len(v.Barcode) > 80 || len(v.Zone) > 96 || v.Zone == "" || v.Zone == "Local" || v.At.Year() < 1900 || v.At.Year() > 2200 {
		return platform.Bad("Check entry details")
	}
	if _, e := time.LoadLocation(v.Zone); e != nil {
		return platform.Bad("Choose a valid time zone")
	}
	if v.End.IsZero() {
		v.End = v.At
	}
	v.At = v.At.UTC()
	v.End = v.End.UTC()
	duration := v.End.Sub(v.At)
	if duration < 0 || duration > 48*time.Hour || v.Distance < 0 || v.Distance > 1e6 || v.Energy < 0 || v.Energy > 1e7 || math.Abs(v.Value) > 1e8 {
		return platform.Bad("Check the duration and measurements")
	}
	if v.Type != "workout" && v.Type != "routine" {
		v.Sets = nil
		v.Distance = 0
		v.Energy = 0
	}
	if err := validateKitchen(v); err != nil {
		return err
	}
	if v.Type != "meal" && v.Type != "recipe" && v.Type != "pantry" {
		v.Meal = nil
		v.Servings = 0
		v.Barcode = ""
	}
	if v.Type != "steps" {
		v.Mode = ""
	}
	if len(v.Signature) > 0 {
		if v.Type != "meal" && v.Type != "recipe" || len(v.Signature) != 64 {
			return platform.Bad("Invalid meal signature")
		}
		for _, n := range v.Signature {
			if n < 0 || n > 1 {
				return platform.Bad("Invalid meal signature")
			}
		}
	}
	switch v.Type {
	case "steps":
		if v.Value != math.Trunc(v.Value) || !slices.Contains([]string{"sensor", "override", "interval", "adjustment"}, v.Mode) || v.Value < 0 && v.Mode != "adjustment" || v.Mode == "interval" && duration <= 0 {
			return platform.Bad("Check steps and interval")
		}
		v.Unit = "steps"
	case "water", "weight", "measurement", "body fat":
		if v.Value <= 0 || v.Type == "body fat" && v.Value > 100 {
			return platform.Bad("Check the recorded amount")
		}
		v.Unit = map[string]string{"water": "ml", "weight": "kg", "measurement": "cm", "body fat": "%"}[v.Type]
	case "workout", "routine":
		if v.Name == "" || len(v.Sets) > 250 || v.Type == "workout" && duration <= 0 {
			return platform.Bad("Choose an exercise and enter its duration")
		}
		for _, set := range v.Sets {
			if !set.validDetails() || set.Exercise == "" || len(set.Exercise) > 160 || set.Reps < 1 || set.Reps > 100000 || set.Load < 0 || set.Load > 100000 {
				return platform.Bad("Check exercises, reps and weight")
			}
		}
		v.Value = duration.Minutes()
		v.Unit = "min"
	case "sleep":
		if duration <= 0 {
			return platform.Bad("Check sleep start and end")
		}
		v.Value = duration.Hours()
		v.Unit = "h"
	case "meal", "recipe", "pantry":
		if v.Type == "pantry" && v.Kitchen.Kind != "batch" && v.Kitchen.Kind != "product" {
			if len(v.Meal) != 0 {
				return platform.Bad("Log stock events without a meal")
			}
			break
		}
		if v.Servings <= 0 || v.Servings > 1e5 || len(v.Meal) == 0 || len(v.Meal) > 100 {
			return platform.Bad("Review each component and serving count")
		}
		var grams, ml float64
		for i, part := range v.Meal {
			if !part.Valid() {
				return platform.Bad("Check serving weights, source and nutrients per 100 g")
			}
			grams += part.Grams
			ml += part.ML
			v.Meal[i].Search = ""
		}
		v.Value = grams
		v.Unit = "g"
		if ml > 0 && grams == 0 {
			v.Value = ml
			v.Unit = "ml"
		} else if ml > 0 {
			v.Value = v.Servings
			v.Unit = "servings"
		}
	case "custom":
		if v.Name == "" || v.Unit == "" {
			return platform.Bad("Name this measurement and its unit")
		}
	}
	if v.Name == "" {
		v.Name = v.Type
	}
	return nil
}

type GoalRevision struct {
	Changed time.Time          `json:"changed"`
	Targets map[string]float64 `json:"targets"`
}

func MergedHealthGoals(previous, patch map[string]float64, clear []string) (map[string]float64, error) {
	result := maps.Clone(previous)
	if result == nil {
		result = map[string]float64{}
	}
	for key, v := range patch {
		if v <= 0 || v > 1e8 || math.IsNaN(v) || strings.TrimSpace(key) == "" || len(key) > 90 {
			return nil, platform.Bad("Enter a positive target or explicitly remove it.")
		}
		result[key] = v
	}
	for _, k := range clear {
		if _, exists := patch[k]; exists {
			return nil, platform.Bad("Choose whether to change or remove this target.")
		}
		delete(result, k)
	}
	if len(result) > 40 {
		return nil, platform.Bad("Choose up to 40 targets")
	}
	return result, nil
}

func HealthSnapshot(a platform.AppRequest, in HealthInput) (any, error) {
	loc, err := time.LoadLocation(in.Zone)
	if in.Zone == "" || in.Zone == "Local" || err != nil {
		return nil, platform.Bad("Choose your time zone")
	}
	day, err := time.ParseInLocation(time.DateOnly, in.Day, loc)
	if err != nil || in.Days < 1 || in.Days > 366 {
		return nil, platform.Bad("Choose a date and a range up to one year")
	}
	entries, pantry := []HealthRow{}, []HealthRow{}
	cursor := ""
	for {
		group, next, e := a.Items([]string{"entry", "pantry"}, cursor)
		if e != nil {
			return nil, e
		}
		for _, item := range group {
			if !item.Owned {
				continue
			}
			var v HealthEntry
			if e = json.Unmarshal(item.Data, &v); e != nil {
				return nil, e
			}
			row := HealthRow{item.ID, item.Version, item.Changed, v}
			if item.Kind == "pantry" {
				pantry = append(pantry, row)
			} else {
				entries = append(entries, row)
			}
		}
		if next == "" {
			break
		}
		cursor = next
	}
	goals, e := a.PersonalSnapshot("goals", "health")
	if e != nil {
		return nil, e
	}
	targets := map[string]float64{}
	if goals.Version > 0 {
		if e = json.Unmarshal(goals.Data, &targets); e != nil {
			return nil, e
		}
	}
	k, e := platform.AppProof("health", a.ID, "offline", "changes")
	if e != nil {
		return nil, e
	}
	history, err := a.PersonalSnapshot("goal-history", "health")
	if err != nil {
		return nil, err
	}
	recent := []GoalRevision{}
	if history.Version > 0 {
		if err = json.Unmarshal(history.Data, &recent); err != nil {
			return nil, err
		}
	}
	return platform.Fields{"kitchen": pantry, "entries": entries, "targets": targets, "goalHistory": recent, "version": goals.Version, "days": HealthDays(entries, day, in.Days), "records": healthBests(entries), "key": k}, nil
}

func healthBests(all []HealthRow) map[string]float64 {
	records := map[string]float64{}
	for _, x := range all {
		v := x.Entry
		if v.Type != "workout" {
			continue
		}
		for _, s := range v.Sets {
			k := s.Exercise + " · kg"
			if !strings.HasSuffix(s.Exercise, " (assisted)") {
				records[k] = max(records[k], s.Load)
			}
			k = s.Exercise + " · reps"
			records[k] = max(records[k], float64(s.Reps))
		}
		if v.Distance > 0 {
			k := fmt.Sprintf("%s · km", v.Name)
			records[k] = max(records[k], v.Distance)
		}
	}
	return records
}
