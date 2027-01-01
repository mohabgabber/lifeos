package main

import (
	"reflect"
	"testing"
)

func TestLearnScheduleTransition(t *testing.T) {
	legacy := reviewEvent{ID: "1", Algorithm: learnAlgorithm, Card: "a", Day: "2026-12-01", Grade: "Good"}
	before, err := replayReviews([]reviewEvent{legacy})
	if err != nil || before.Cards["a"].Interval != 1 {
		t.Fatal(before, err)
	}
	events := []reviewEvent{legacy, {ID: "2", Algorithm: learnFSRS, Card: "a", Day: "2026-12-02", Grade: "Easy"}}
	after, err := replayReviews(events)
	s := after.Cards["a"]
	if err != nil || s.Stability <= 0 || s.Difficulty <= 0 || len(s.Next) != 3 {
		t.Fatal(after, err)
	}
	again, _ := replayReviews(events)
	if !reflect.DeepEqual(after, again) {
		t.Fatal("schedule drift")
	}
	undo, err := replayReviews(append(events, reviewEvent{ID: "3", Undo: "2"}))
	if err != nil || !reflect.DeepEqual(before.Cards, undo.Cards) {
		t.Fatal(undo, err)
	}
}
