package workspace

import (
	academymodel "lifeos/backend/academy/model"
	"reflect"
	"testing"
)

func TestLearnScheduleTransition(t *testing.T) {
	legacy := academymodel.ReviewEvent{ID: "1", Algorithm: academymodel.LearnAlgorithm, Card: "a", Day: "2026-12-01", Grade: "Good"}
	before, err := academymodel.ReplayReviews([]academymodel.ReviewEvent{legacy})
	if err != nil || before.Cards["a"].Interval != 1 {
		t.Fatal(before, err)
	}
	events := []academymodel.ReviewEvent{legacy, {ID: "2", Algorithm: academymodel.LearnFSRS, Card: "a", Day: "2026-12-02", Grade: "Easy"}}
	after, err := academymodel.ReplayReviews(events)
	s := after.Cards["a"]
	if err != nil || s.Stability <= 0 || s.Difficulty <= 0 || len(s.Next) != 3 {
		t.Fatal(after, err)
	}
	again, _ := academymodel.ReplayReviews(events)
	if !reflect.DeepEqual(after, again) {
		t.Fatal("schedule drift")
	}
	undo, err := academymodel.ReplayReviews(append(events, academymodel.ReviewEvent{ID: "3", Undo: "2"}))
	if err != nil || !reflect.DeepEqual(before.Cards, undo.Cards) {
		t.Fatal(undo, err)
	}
}
