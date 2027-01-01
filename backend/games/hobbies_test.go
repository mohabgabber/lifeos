package games

import (
	"lifeos/backend/internal/platform"
	"testing"
)

func TestHobbyKochCheckpoint(t *testing.T) {
	var course []HobbyAttempt
	for i := 0; i < 11; i++ {
		p := HobbyAttempt{ID: platform.RandomID(), Topic: "Morse", Drill: "Koch quiz", Level: 1, Signal: "M", Total: 1}
		if i >= 2 {
			p.Correct = 1
		}
		course = updateKoch(course, p)
	}
	latest := course[0].ID
	stale := HobbyAttempt{ID: "late", Level: 1, Signal: "K"}
	course = updateKoch(course, stale)
	if len(course) != 10 || course[0].ID != latest {
		t.Fatal("late miss undid a pass")
	}
	course = updateKoch(course, HobbyAttempt{ID: "next", Level: 2, Signal: "U"})
	course = updateKoch(course, stale)
	if len(course) != 1 || course[0].ID != "next" {
		t.Fatal("incorrect level after sync")
	}
}
