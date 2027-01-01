package daily

import (
	academymodel "lifeos/backend/academy/model"
	dailymodel "lifeos/backend/daily/model"
	dailyrecords "lifeos/backend/daily/records"
	"testing"
	"time"
)

func TestLifeReviewMeasures(t *testing.T) {
	var m dailyrecords.LifeMeasures
	m.Init()
	m.Reviews([]academymodel.ReviewEvent{{ID: "a", Card: "x", Day: "2026-12-26", Grade: "Good"}, {ID: "b", Card: "x", Day: "2026-12-26", Grade: "Again"}, {ID: "u", Undo: "b", Day: "2026-12-26", Grade: "Undo"}, {ID: "a", Card: "x", Day: "2026-12-26", Grade: "Good"}, {ID: "c", Card: "x", Day: "2026-12-27", Grade: "Easy"}}, time.UTC, "2026-12-01", "2026-12-27", nil)
	if m.Reviewed["2026-12-26"] != 1 || m.Learned["2026-12-26"] != 1 || m.Learned["2026-12-27"] != 0 || m.Recall["2026-12-27"] != 1 {
		t.Fatalf("Incorrect undo or repeat handling %#v", m)
	}
}

func TestLifeContributionWindow(t *testing.T) {
	var m dailyrecords.LifeMeasures
	m.Init()
	m.Study = dailymodel.LifeMeasure{"2026-11-30": 1, "2026-12-01": 5, "2026-12-06": 3, "2026-12-31": 999}
	l := dailymodel.LifeLog{Joined: "2026-12-04", Team: "study", Days: map[string]dailymodel.LifeScore{"2026-12-06": {Sessions: 5}}}
	if m.ExtraTeam(l, "2026-12-27") != 3 || dailymodel.LifeShare(l, "2026-12-27").Amount != 0 {
		t.Fatal("Shared other scores or events outside opted-in dates")
	}
	l.Joined = ""
	if m.ExtraTeam(l, "2026-12-27") != 0 {
		t.Fatal("Missing opt-in should prevent sharing")
	}
}
