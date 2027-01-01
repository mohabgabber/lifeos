package model

import (
	"encoding/json"
	"lifeos/backend/internal/platform"
	"net/http"
	"slices"
	"time"
)

// One resumable plan per member. Completed workouts remain regular Health
// entries, never overwritten by edits to this private in-progress record.
type GymRoutine struct {
	Plan []string `json:"plan"`
	Sets int      `json:"sets"`
	Reps int      `json:"reps"`
	Rest int      `json:"rest"`
}

type GymState struct {
	Routines map[string]GymRoutine `json:"routines,omitempty"`
	Quiet    bool                  `json:"quiet,omitempty"`
	Bell     bool                  `json:"bell,omitempty"`

	Plan        []string            `json:"plan"`
	Equipment   []string            `json:"equipment"`
	Muscle      string              `json:"muscle"`
	Minutes     int                 `json:"minutes"`
	Sets        []WorkoutSet        `json:"sets"`
	Index       int                 `json:"index"`
	Started     *time.Time          `json:"started"`
	Rest        *time.Time          `json:"rest"`
	Pounds      bool                `json:"pounds"`
	Each        bool                `json:"each"`
	RepsDraft   string              `json:"repsDraft"`
	LoadDraft   string              `json:"loadDraft"`
	Assisted    bool                `json:"assisted"`
	Program     string              `json:"program"`
	Recovery    string              `json:"recovery"`
	Excluded    []string            `json:"excluded"`
	Schedule    map[string][]string `json:"schedule"`
	Machines    map[string]string   `json:"machines"`
	Locations   map[string][]string `json:"locations"`
	Location    string              `json:"location"`
	Setup       map[string]string   `json:"setup"`
	Increments  map[string]float64  `json:"increments,omitempty"`
	Timed       bool                `json:"timed"`
	Warmup      bool                `json:"warmup"`
	Effort      int                 `json:"effort"`
	Revision    string              `json:"revision"`
	RestSeconds int                 `json:"restSeconds"`
	PlannedSets int                 `json:"plannedSets"`
	PlannedReps int                 `json:"plannedReps"`
}

func (g GymState) Valid() bool {
	if len(g.Routines) > 40 {
		return false
	}
	for name, routine := range g.Routines {
		if len(name) == 0 || len(name) > 64 || len(routine.Plan) == 0 || len(routine.Plan) > 100 || routine.Sets < 1 || routine.Sets > 20 || routine.Reps < 1 || routine.Reps > 100 || routine.Rest < 0 || routine.Rest > 600 {
			return false
		}
		for _, id := range routine.Plan {
			if len(id) == 0 || len(id) > 200 {
				return false
			}
		}
	}
	if len(g.Increments) > 200 {
		return false
	}
	for id, kg := range g.Increments {
		if len(id) > 260 || kg <= 0 || kg > 100 {
			return false
		}
	}
	if len(g.Location) > 48 || len(g.Locations) > 20 || len(g.Setup) > 200 || g.Effort < 0 || g.Effort > 10 {
		return false
	}
	for name, list := range g.Locations {
		if len(name) > 48 || len(list) > 100 {
			return false
		}
		for _, v := range list {
			if len(v) > 100 {
				return false
			}
		}
	}
	for k, v := range g.Setup {
		if len(k) > 260 || len(v) > 512 {
			return false
		}
	}
	if len(g.RepsDraft) > 32 || len(g.LoadDraft) > 32 || len(g.Program) > 40 || len(g.Recovery) > 30 || len(g.Excluded) > 100 || len(g.Schedule) > 7 || len(g.Machines) > 200 || g.Each && g.Assisted {
		return false
	}
	for k, v := range g.Schedule {
		if len(k) != 1 || k < "1" || k > "7" || len(v) > 100 {
			return false
		}
		for _, id := range v {
			if len(id) > 200 {
				return false
			}
		}
	}
	for k, v := range g.Machines {
		if len(k) > 200 || len(v) > 64 {
			return false
		}
	}
	for _, v := range g.Excluded {
		if len(v) > 200 {
			return false
		}
	}
	if len(g.Plan) > 100 || len(g.Equipment) > 100 || len(g.Muscle) > 100 || len(g.Sets) > 250 || g.Index < 0 || g.Index >= max(1, len(g.Plan)) || !slices.Contains([]int{15, 30, 45, 60}, g.Minutes) || len(g.Revision) < 8 || len(g.Revision) > 100 {
		return false
	}
	if g.Started != nil && len(g.Plan) == 0 || g.RestSeconds < 0 || g.RestSeconds > 600 || g.PlannedReps < 1 || g.PlannedReps > 100 || g.PlannedSets < 1 || g.PlannedSets > 20 {
		return false
	}
	for _, list := range [][]string{g.Plan, g.Equipment} {
		for _, v := range list {
			if len(v) == 0 || len(v) > 200 {
				return false
			}
		}
	}
	for _, s := range g.Sets {
		if !s.validDetails() || s.Exercise == "" || len(s.Exercise) > 160 || s.Load < 0 || s.Load > 100000 || s.Reps < 1 || s.Reps > 100000 {
			return false
		}
	}
	return true
}

func GymSession(a platform.AppRequest, r *http.Request) (any, error) {
	var in struct {
		Version int       `json:"version"`
		State   *GymState `json:"state"`
	}
	if err := platform.Decode(r, &in); err != nil {
		return nil, err
	}
	if in.State == nil {
		return a.PersonalSnapshot("gym", "active")
	}
	if !in.State.Valid() {
		return nil, platform.Bad("Check your gym plan and sets.")
	}
	old, err := a.Personal("gym", "active")
	if err != nil {
		return nil, err
	}
	if in.Version != old.Version {
		var stored GymState
		if json.Unmarshal(old.Data, &stored) == nil && stored.Revision == in.State.Revision {
			return old, nil
		}
		return nil, platform.Problem{Code: 409, Text: "Your workout changed on another device. Choose which session to continue."}
	}
	return a.Save(old, in.State)
}
