package main

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestGymCompanionPreferences(t *testing.T) {
	routine := gymRoutine{Plan: []string{"pace/oed/machine-chest-press", "Leg_Press"}, Sets: 3, Reps: 8, Rest: 75}
	session := gymState{
		Plan: routine.Plan, Minutes: 30, PlannedSets: 2, PlannedReps: 10, Revision: "revision-11",
		Quiet: true, Bell: true, Routines: map[string]gymRoutine{"Tuesday": routine},
		Sets: []workoutSet{{Exercise: "Machine Chest Press (tempo)", Reps: 8, Load: 25}},
	}
	raw, err := json.Marshal(session)
	if err != nil {
		t.Fatal(err)
	}
	var restored gymState
	if err = json.Unmarshal(raw, &restored); err != nil || !restored.valid() || !restored.Quiet || !restored.Bell || restored.Routines["Tuesday"].Plan[0] != routine.Plan[0] {
		t.Fatal("round trip", err)
	}
	for _, invalid := range []gymRoutine{
		{Plan: []string{}, Sets: 3, Reps: 6},
		{Plan: []string{strings.Repeat("x", 201)}, Sets: 3, Reps: 6},
		{Plan: routine.Plan, Sets: 0, Reps: 6},
		{Plan: routine.Plan, Sets: 3, Reps: 6, Rest: -1},
	} {
		restored.Routines["Tuesday"] = invalid
		if restored.valid() {
			t.Error("accepted invalid routine", invalid)
		}
	}
	restored.Routines = nil
	if !restored.valid() {
		t.Fatal("legacy session rejected")
	}
}
