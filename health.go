package main

import (
	"bytes"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"net/http"
	"slices"
	"strings"
	"time"
	_ "time/tzdata"
)

type workoutSet struct {
	Exercise string  `json:"exercise"`
	Reps     int     `json:"reps"`
	Load     float64 `json:"load"`
	Unit     string  `json:"unit,omitempty"`
	Effort   int     `json:"effort,omitempty"`
	Warmup   bool    `json:"warmup,omitempty"`
	Timed    bool    `json:"timed,omitempty"`
	Notes    string  `json:"notes,omitempty"`
}

func (w workoutSet) validDetails() bool {
	return w.Effort >= 0 && w.Effort <= 10 && (w.Unit == "" || w.Unit == "kg" || w.Unit == "lb") && len(w.Notes) <= 512
}

type healthEntry struct {
	Kitchen      *kitchenInfo `json:"kitchen,omitempty"`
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
	Sets         []workoutSet `json:"sets,omitempty"`
	Meal         []foodPart   `json:"meal,omitempty"`
	Servings     float64      `json:"servings"`
	Barcode      string       `json:"barcode"`
	Signature    []float64    `json:"signature,omitempty"`
	Notes        string       `json:"notes"`
}
type healthInput struct {
	ID         string             `json:"id"`
	Version    int                `json:"version"`
	Confirm    bool               `json:"confirm"`
	Review     bool               `json:"review"`
	Entry      healthEntry        `json:"entry"`
	Day        string             `json:"day"`
	Zone       string             `json:"zone"`
	Days       int                `json:"days"`
	Query      string             `json:"query"`
	Goals      map[string]float64 `json:"goals"`
	ClearGoals []string           `json:"clearGoals"`
}
type healthRow struct {
	ID      string      `json:"id"`
	Version int         `json:"version"`
	Changed time.Time   `json:"changed"`
	Entry   healthEntry `json:"entry"`
}

var healthTypes = []string{"steps", "water", "weight", "sleep", "body fat", "measurement", "workout", "meal", "routine", "recipe", "custom"}

func (s *server) healthRoutes(register func(string, endpoint)) {
	s.registerApp(register, "health", strings.Fields("life-progress snapshot save erase targets foods product recipe-import recognize machine gym photos photo-add photo-view photo-remove coach scan planner continuation recaps"), func(a appRequest, op string, r *http.Request) (any, error) {
		if op == "gym" {
			return gymSession(a, r)
		}
		if op == "machine" {
			return s.recognizeMachine(a, r)
		}
		if op == "life-progress" {
			return s.lifeProgress(a, r)
		}
		if op == "continuation" {
			return s.wellbeingContinuation(a, r)
		}
		if op == "recaps" {
			return s.wellbeingRecap(a, r)
		}
		if op == "planner" {
			return healthPlanAPI(a, r)
		}
		if op == "coach" {
			return s.coachAPI(a, r)
		}
		if op == "scan" {
			return recognizeWithCloud(a, r, s)
		}
		if op == "snapshot" {
			return s.healthBoard(a, r)
		}
		return healthAPI(a, op, r)
	})
}
func healthAPI(a appRequest, op string, r *http.Request) (any, error) {
	if strings.HasPrefix(op, "photo") {
		return healthPhotos(a, op, r)
	}
	if op == "recognize" {
		return recognizeMeal(a, r)
	}
	var in healthInput
	if e := decode(r, &in); e != nil {
		return nil, e
	}
	switch op {
	case "product":
		return kitchenBarcode(a.ctx, in.Query, in.Confirm)
	case "recipe-import":
		return importRecipe(a.ctx, in.Query)
	case "foods":
		return fields{"foods": findFoods(in.Query), "ingredients": ingredients(in.ID)}, nil
	case "snapshot":
		raw, err := healthSnapshot(a, in)
		if err != nil {
			return nil, err
		}
		data := raw.(fields)
		profile, details, err := decodeCoach(a.personalSnapshot("coach-profile", "settings"))
		if err != nil {
			return nil, err
		}
		entries := data["entries"].([]healthRow)
		data["body"] = bodySummary(entries, details, profile.Changed, time.Now())
		if _, err := projectDaily(a, r, "daily"); err == nil {
			if m, err := projectDaily(a, r, "mind"); err == nil {
				zone, _ := time.LoadLocation(in.Zone)
				today, _ := time.ParseInLocation(time.DateOnly, in.Day, zone)
				times, err := sleepFromTimers(m, today.AddDate(0, 0, 1-in.Days).UnixMilli(), today.AddDate(0, 0, 1).UnixMilli())
				if err != nil {
					return nil, err
				}
				for _, v := range times {
					entries = append(entries, healthRow{ID: "daily-" + v.ID, Entry: healthEntry{Type: "sleep", At: time.UnixMilli(v.Start), End: time.UnixMilli(v.End)}})
				}
				if len(times) > 0 {
					data["days"] = healthDays(entries, today, in.Days)
				}
			}
		}
		return data, nil
	case "targets":
		if in.Goals == nil || len(in.Goals) > 40 || len(in.ClearGoals) > 40 {
			return nil, bad("Choose up to 40 targets")
		}
		for key, v := range in.Goals {
			if strings.TrimSpace(key) == "" || len(key) > 90 || v < 0 || v > 1e8 {
				return nil, bad("Check the target amount")
			}
		}
		x, e := a.personal("goals", "health")
		if e != nil {
			return nil, e
		}
		previous := map[string]float64{}
		if x.Version > 0 {
			if e = json.Unmarshal(x.Data, &previous); e != nil {
				return nil, e
			}
		}
		next, e := mergedHealthGoals(previous, in.Goals, in.ClearGoals)
		if e != nil {
			return nil, e
		}
		if maps.Equal(previous, next) {
			return x, nil
		}
		if x.Version != in.Version {
			return nil, problem{409, "Targets changed on another device. Refresh and review."}
		}
		if x.Version > 0 {
			h, err := a.personal("goal-history", "health")
			if err != nil {
				return nil, err
			}
			var recent []goalRevision
			if h.Version > 0 {
				if err = json.Unmarshal(h.Data, &recent); err != nil {
					return nil, err
				}
			}
			recent = append([]goalRevision{{x.Changed, previous}}, recent...)
			if _, err = a.save(h, recent[:min(len(recent), 12)]); err != nil {
				return nil, err
			}
		}
		return a.save(x, next)
	case "erase":
		x, e := a.get(in.ID, true)
		if e != nil {
			return nil, e
		}
		if !x.Owned || (x.Kind != "entry" && x.Kind != "pantry") || !in.Confirm {
			return nil, missing
		}
		if e := invalidateBriefs(a); e != nil {
			return nil, e
		}
		return done, a.erase(x.ID, in.Version)
	case "save":
		return saveHealth(a, in, false)
	}
	return nil, missing
}

func saveHealth(a appRequest, in healthInput, sensorSync bool) (any, error) {
	v := in.Entry
	kind := "entry"
	if v.Type == "pantry" {
		kind = "pantry"
	}
	if err := v.validate(); err != nil {
		return nil, err
	}
	if len(v.Meal) > 0 && !in.Review {
		return nil, bad("Review ingredients and amounts before saving")
	}
	if v.Source == "Health Connect" || v.Source == "Phone sensor" {
		if v.Type != "steps" || v.Mode != "sensor" || !in.Confirm {
			return nil, bad("Confirm the aggregate step import")
		}
		loc, _ := time.LoadLocation(v.Zone)
		at := v.At.In(loc)
		if at.Hour() != 0 || at.Minute() != 0 || at.Second() != 0 || at.Nanosecond() != 0 || !v.End.Equal(at.AddDate(0, 0, 1)) {
			return nil, bad("Import one local day per aggregate")
		}
		v.External = "steps/" + at.Format(time.DateOnly) + "/" + v.Zone
	} else if v.Source != "manual" || v.Mode == "sensor" {
		return nil, bad("Check the activity source")
	}
	if len(v.External) < 12 || len(v.External) > 160 {
		return nil, bad("Supply a unique log identifier")
	}
	key, e := appProof("health", a.ID, "record/"+v.Source, v.External)
	if e != nil {
		return nil, e
	}
	id := digest(key)
	if err := privacyLock(a); err != nil {
		return nil, err
	}
	if v.Mode == "sensor" {
		cutoff, err := privacyCutoff(a, "health")
		if err != nil {
			return nil, err
		}
		if cutoff > 0 && v.At.UnixMilli() <= cutoff {
			if sensorSync {
				return done, nil
			}
			return nil, problem{409, "This step summary begins before your Health deletion. New full days will sync."}
		}
	}
	if in.ID != "" && in.ID != id {
		return nil, missing
	}
	if _, e = a.tx.ExecContext(a.ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1,144))", id); e != nil {
		return nil, e
	}
	x, e := a.get(id, true)
	if errors.Is(e, sql.ErrNoRows) {
		if in.Version != 0 || in.ID != "" {
			return nil, problem{409, "This entry was removed. Review the pending change."}
		}
		if removed, err := privacyErased(a, id); err != nil {
			return nil, err
		} else if removed {
			return nil, problem{409, "This record was deleted from Privacy Center. Discard this pending edit."}
		}
		x = appItem{ID: id, Kind: kind, Audience: "private"}
	} else if e != nil {
		return nil, e
	} else {
		if !x.Owned || x.Kind != kind {
			return nil, missing
		}
		raw, e := json.Marshal(v)
		if e != nil {
			return nil, e
		}
		if bytes.Equal(raw, x.Data) {
			return x, nil
		}
		if sensorSync && v.Mode == "sensor" {
			var old healthEntry
			if e = json.Unmarshal(x.Data, &old); e != nil {
				return nil, e
			}
			if old.Mode != "sensor" || old.Source != v.Source || old.External != v.External || old.Value >= v.Value {
				return x, nil
			}
		} else if x.Version != in.Version {
			return nil, problem{409, "Another device changed this entry. Refresh and review."}
		}
	}
	return a.save(x, v)
}

func (v *healthEntry) validate() error {
	if v.ClockSession != "" {
		_, err := hex.DecodeString(v.ClockSession)
		if err != nil || len(v.ClockSession) != 64 || v.Type != "workout" || v.Source != "manual" {
			return bad("Choose an Exercise timer from Daily")
		}
	}
	v.Name = strings.TrimSpace(v.Name)
	if (v.Type != "pantry" && !slices.Contains(healthTypes, v.Type)) || len(v.Name) > 256 || len(v.Unit) > 48 || len(v.Notes) > 16000 || len(v.Barcode) > 80 || len(v.Zone) > 96 || v.Zone == "" || v.Zone == "Local" || v.At.Year() < 1900 || v.At.Year() > 2200 {
		return bad("Check entry details")
	}
	if _, e := time.LoadLocation(v.Zone); e != nil {
		return bad("Choose a valid time zone")
	}
	if v.End.IsZero() {
		v.End = v.At
	}
	v.At = v.At.UTC()
	v.End = v.End.UTC()
	duration := v.End.Sub(v.At)
	if duration < 0 || duration > 48*time.Hour || v.Distance < 0 || v.Distance > 1e6 || v.Energy < 0 || v.Energy > 1e7 || math.Abs(v.Value) > 1e8 {
		return bad("Check the duration and measurements")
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
			return bad("Invalid meal signature")
		}
		for _, n := range v.Signature {
			if n < 0 || n > 1 {
				return bad("Invalid meal signature")
			}
		}
	}
	switch v.Type {
	case "steps":
		if v.Value != math.Trunc(v.Value) || !slices.Contains([]string{"sensor", "override", "interval", "adjustment"}, v.Mode) || v.Value < 0 && v.Mode != "adjustment" || v.Mode == "interval" && duration <= 0 {
			return bad("Check steps and interval")
		}
		v.Unit = "steps"
	case "water", "weight", "measurement", "body fat":
		if v.Value <= 0 || v.Type == "body fat" && v.Value > 100 {
			return bad("Check the recorded amount")
		}
		v.Unit = map[string]string{"water": "ml", "weight": "kg", "measurement": "cm", "body fat": "%"}[v.Type]
	case "workout", "routine":
		if v.Name == "" || len(v.Sets) > 250 || v.Type == "workout" && duration <= 0 {
			return bad("Choose an exercise and enter its duration")
		}
		for _, set := range v.Sets {
			if !set.validDetails() || set.Exercise == "" || len(set.Exercise) > 160 || set.Reps < 1 || set.Reps > 100000 || set.Load < 0 || set.Load > 100000 {
				return bad("Check exercises, reps and weight")
			}
		}
		v.Value = duration.Minutes()
		v.Unit = "min"
	case "sleep":
		if duration <= 0 {
			return bad("Check sleep start and end")
		}
		v.Value = duration.Hours()
		v.Unit = "h"
	case "meal", "recipe", "pantry":
		if v.Type == "pantry" && v.Kitchen.Kind != "batch" && v.Kitchen.Kind != "product" {
			if len(v.Meal) != 0 {
				return bad("Log stock events without a meal")
			}
			break
		}
		if v.Servings <= 0 || v.Servings > 1e5 || len(v.Meal) == 0 || len(v.Meal) > 100 {
			return bad("Review each component and serving count")
		}
		var grams, ml float64
		for i, part := range v.Meal {
			if !part.valid() {
				return bad("Check serving weights, source and nutrients per 100 g")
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
			return bad("Name this measurement and its unit")
		}
	}
	if v.Name == "" {
		v.Name = v.Type
	}
	return nil
}

type goalRevision struct {
	Changed time.Time          `json:"changed"`
	Targets map[string]float64 `json:"targets"`
}

func mergedHealthGoals(previous, patch map[string]float64, clear []string) (map[string]float64, error) {
	result := maps.Clone(previous)
	if result == nil {
		result = map[string]float64{}
	}
	for key, v := range patch {
		if v <= 0 || v > 1e8 || math.IsNaN(v) || strings.TrimSpace(key) == "" || len(key) > 90 {
			return nil, bad("Enter a positive target or explicitly remove it.")
		}
		result[key] = v
	}
	for _, k := range clear {
		if _, exists := patch[k]; exists {
			return nil, bad("Choose whether to change or remove this target.")
		}
		delete(result, k)
	}
	if len(result) > 40 {
		return nil, bad("Choose up to 40 targets")
	}
	return result, nil
}
func healthSnapshot(a appRequest, in healthInput) (any, error) {
	loc, err := time.LoadLocation(in.Zone)
	if in.Zone == "" || in.Zone == "Local" || err != nil {
		return nil, bad("Choose your time zone")
	}
	day, err := time.ParseInLocation(time.DateOnly, in.Day, loc)
	if err != nil || in.Days < 1 || in.Days > 366 {
		return nil, bad("Choose a date and a range up to one year")
	}
	entries, pantry := []healthRow{}, []healthRow{}
	cursor := ""
	for {
		group, next, e := a.items([]string{"entry", "pantry"}, cursor)
		if e != nil {
			return nil, e
		}
		for _, item := range group {
			if !item.Owned {
				continue
			}
			var v healthEntry
			if e = json.Unmarshal(item.Data, &v); e != nil {
				return nil, e
			}
			row := healthRow{item.ID, item.Version, item.Changed, v}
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
	goals, e := a.personalSnapshot("goals", "health")
	if e != nil {
		return nil, e
	}
	targets := map[string]float64{}
	if goals.Version > 0 {
		if e = json.Unmarshal(goals.Data, &targets); e != nil {
			return nil, e
		}
	}
	k, e := appProof("health", a.ID, "offline", "changes")
	if e != nil {
		return nil, e
	}
	history, err := a.personalSnapshot("goal-history", "health")
	if err != nil {
		return nil, err
	}
	recent := []goalRevision{}
	if history.Version > 0 {
		if err = json.Unmarshal(history.Data, &recent); err != nil {
			return nil, err
		}
	}
	return fields{"kitchen": pantry, "entries": entries, "targets": targets, "goalHistory": recent, "version": goals.Version, "days": healthDays(entries, day, in.Days), "records": healthBests(entries), "key": k}, nil
}
func healthBests(all []healthRow) map[string]float64 {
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
