package main

import (
	"testing"
	"time"
)

func TestLifeReviewMeasures(t *testing.T) {
	var m lifeMeasures
	m.init()
	m.reviews([]reviewEvent{{ID: "a", Card: "x", Day: "2026-12-26", Grade: "Good"}, {ID: "b", Card: "x", Day: "2026-12-26", Grade: "Again"}, {ID: "u", Undo: "b", Day: "2026-12-26", Grade: "Undo"}, {ID: "a", Card: "x", Day: "2026-12-26", Grade: "Good"}, {ID: "c", Card: "x", Day: "2026-12-27", Grade: "Easy"}}, time.UTC, "2026-12-01", "2026-12-27", nil)
	if m.Reviewed["2026-12-26"] != 1 || m.Learned["2026-12-26"] != 1 || m.Learned["2026-12-27"] != 0 || m.Recall["2026-12-27"] != 1 {
		t.Fatalf("Incorrect undo or repeat handling %#v", m)
	}
}
func TestLifeContributionWindow(t *testing.T) {
	var m lifeMeasures
	m.init()
	m.Study = lifeMeasure{"2026-11-30": 1, "2026-12-01": 5, "2026-12-06": 3, "2026-12-31": 999}
	l := lifeLog{Joined: "2026-12-04", Team: "study", Days: map[string]lifeScore{"2026-12-06": {Sessions: 5}}}
	if m.extraTeam(l, "2026-12-27") != 3 || lifeShare(l, "2026-12-27").Amount != 0 {
		t.Fatal("Shared other scores or events outside opted-in dates")
	}
	l.Joined = ""
	if m.extraTeam(l, "2026-12-27") != 0 {
		t.Fatal("Missing opt-in should prevent sharing")
	}
}
