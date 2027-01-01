package academy

import (
	academymodel "lifeos/backend/academy/model"
	"testing"
	"time"
)

func TestAcademyJourney(t *testing.T) {
	var j academymodel.AcademyJourney
	now := time.Date(2026, 12, 25, 15, 40, 0, 0, time.UTC)
	j.Prepare(now)
	if a := j.Earn("lesson", "1", 1); a == nil || a.XP != 20 || !a.Major {
		t.Fatal(a)
	}
	if j.Earn("lesson", "1", 1) != nil || j.Earn("unknown", "1", 1) != nil {
		t.Fatal("duplicate")
	}
	if a := j.Earn("lesson", "2", 1); a == nil || a.Title != "Daily goal reached" {
		t.Fatal(a)
	}
	j.Earn("review", "a", 600)
	if j.XP != 160 || j.Streak != 1 || j.Earn("review", "b", 1) != nil {
		t.Fatal(j)
	}
	j.Prepare(now.AddDate(0, 0, 1))
	if a := j.Earn("lesson", "1", 1); a == nil || j.Streak != 2 || j.XP != 180 || j.Counts["lesson"] != 1 {
		t.Fatal(j)
	}
	j.Prepare(now.AddDate(0, 0, 3))
	if j.Streak != 0 || j.Best != 2 {
		t.Fatal(j)
	}
	j.Prepare(now.AddDate(0, 0, 40))
	if len(j.Days) != 0 || j.Total["lesson"] != 3 {
		t.Fatal(j)
	}
}
