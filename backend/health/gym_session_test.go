package health

import (
	"encoding/json"
	healthmodel "lifeos/backend/health/model"
	"strings"
	"testing"
)

func TestGymCompanionPreferences(t *testing.T) {
	routine := healthmodel.GymRoutine{Plan: []string{"pace/oed/machine-chest-press", "Leg_Press"}, Sets: 3, Reps: 8, Rest: 75}
	session := healthmodel.GymState{
		Plan: routine.Plan, Minutes: 30, PlannedSets: 2, PlannedReps: 10, Revision: "revision-11",
		Quiet: true, Bell: true, Routines: map[string]healthmodel.GymRoutine{"Tuesday": routine},
		Sets: []healthmodel.WorkoutSet{{Exercise: "Machine Chest Press (tempo)", Reps: 8, Load: 25}},
	}
	raw, err := json.Marshal(session)
	if err != nil {
		t.Fatal(err)
	}
	var restored healthmodel.GymState
	if err = json.Unmarshal(raw, &restored); err != nil || !restored.Valid() || !restored.Quiet || !restored.Bell || restored.Routines["Tuesday"].Plan[0] != routine.Plan[0] {
		t.Fatal("round trip", err)
	}
	for _, invalid := range []healthmodel.GymRoutine{
		{Plan: []string{}, Sets: 3, Reps: 6},
		{Plan: []string{strings.Repeat("x", 201)}, Sets: 3, Reps: 6},
		{Plan: routine.Plan, Sets: 0, Reps: 6},
		{Plan: routine.Plan, Sets: 3, Reps: 6, Rest: -1},
	} {
		restored.Routines["Tuesday"] = invalid
		if restored.Valid() {
			t.Error("accepted invalid routine", invalid)
		}
	}
	restored.Routines = nil
	if !restored.Valid() {
		t.Fatal("legacy session rejected")
	}
}
