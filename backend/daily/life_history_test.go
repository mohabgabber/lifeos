package daily

import (
	dailymodel "lifeos/backend/daily/model"
	dailyrecords "lifeos/backend/daily/records"
	"lifeos/backend/internal/platform"
	"lifeos/backend/projects"
	projectsmodel "lifeos/backend/projects/model"
	"slices"
	"testing"
	"time"
)

func TestLifeHistorySeparatesCalendarYearsAndMissingDates(t *testing.T) {
	loc := time.FixedZone("Local", 7200)
	h := dailyrecords.NewLifeHistory(time.Date(2026, 7, 12, 0, 0, 0, 0, loc), "2026-12-08")
	h.At("music", time.Date(2025, 12, 31, 23, 5, 0, 0, time.UTC), 18.5)
	h.Tally("music", "2026-01-01", 1.5)
	h.Tally("music", "2026-07-12", 10)
	h.Tally("study", "2026-07-12", 30)
	h.Tally("study", "2026-07-04", 30)
	h.Tally("focus", "2025-07-12", 15)
	h.Tally("games", "2025-06-12", 9)
	h.Tally("games", "2026-12-25", 10)
	h.Tally("expenses", "2026-07-10", 0)
	out := platform.Fields{}
	h.Write(out)
	if out["year"] != 2026 || out["days"] != 3 || out["bestDay"] != "2026-07-12" {
		t.Fatalf("Wrong coverage %#v", out)
	}
	if dates := out["monthDays"].([]string); !slices.Equal(dates, []string{"2026-07-04", "2026-07-12"}) {
		t.Fatal(dates)
	}
	months := out["months"].([]platform.Fields)
	if len(months) != 2 || months[0]["month"] != "2026-01" || months[1]["month"] != "2026-07" {
		t.Fatal(months)
	}
	if on := out["onThisDay"].([]platform.Fields); len(on) != 1 || on[0]["day"] != "2025-07-12" {
		t.Fatal(on)
	}
	metrics := out["metrics"].([]platform.Fields)
	if len(metrics) != 2 || metrics[0]["value"] != 30.0 || metrics[0]["bestDay"] != "2026-01-01" || metrics[1]["bestDay"] != "2026-07-04" {
		t.Fatal(metrics)
	}
}

func TestLifeTimelineTimedCoverage(t *testing.T) {
	day := time.Date(2026, 7, 12, 0, 0, 0, 0, time.UTC)
	h := dailyrecords.NewLifeHistory(day, "2026-07-12")
	at := func(n int) int64 { return day.Add(time.Duration(n) * time.Hour).UnixMilli() }
	p := dailymodel.Panel("", "")
	p.Row("Amount hidden", "", platform.Fields{"app": "finance", "at": at(24)})
	p.Row("Reading", "", platform.Fields{"app": "learning", "at": at(9), "end": at(10)})
	p.Row("Sleep", "", platform.Fields{"app": "health", "at": at(0), "end": at(7)})
	p.Row("Pulse", "", platform.Fields{"app": "health", "at": at(6)})
	out := platform.Fields{}
	h.Timeline(p, out, day.Add(11*time.Hour))
	gaps := out["gaps"].([]platform.Fields)
	if len(gaps) != 1 || gaps[0]["start"] != at(7) || gaps[0]["end"] != at(9) {
		t.Fatal(gaps)
	}
	rows := out["events"].([]platform.Fields)
	if rows[0]["title"] != "Sleep" || rows[2]["source"] != "learning" || rows[3]["allDay"] != true {
		t.Fatal(rows)
	}
}

func TestLifeHistoryTravelCoverageAndEndpoints(t *testing.T) {
	points := []dailymodel.RoutePoint{{At: 0}, {At: 60000}, {At: 2400000}, {At: 2460000, Accuracy: 151}, {At: 2520000}}
	minutes, gaps := dailymodel.LifeTravelStats(points)
	if minutes != 1 || gaps != 3 {
		t.Fatalf("%d minutes %d gaps", minutes, gaps)
	}
	small := dailymodel.LifeSample(points, 3)
	if len(small) != 3 || small[0] != points[0] || small[2] != points[4] {
		t.Fatal(small)
	}
}

func TestLifeProjectHistoryChecksMembershipAndOwnership(t *testing.T) {
	p := projects.ProjectRecord{X: platform.AppItem{Owner: "owner"}, ProjectData: projectsmodel.ProjectData{Roles: map[string]string{"joined": "Editor"}}}
	task := projectsmodel.ProjectTask{Stage: "Done", Completed: "2026-12-31"}
	if !lifeTaskVisible(p, task, "owner") || lifeTaskVisible(p, task, "joined") {
		t.Fatal("Unassigned task attributed to a contributor")
	}
	task.Assignee = "joined"
	if lifeTaskVisible(p, task, "owner") || !lifeTaskVisible(p, task, "joined") {
		t.Fatal("Incorrect attribution")
	}
	delete(p.Roles, "joined")
	if lifeTaskVisible(p, task, "joined") {
		t.Fatal("Removed member could see a past task")
	}
	task.Assignee = "owner"
	task.Stage = "Ready"
	if lifeTaskVisible(p, task, "owner") {
		t.Fatal("Reopened task still counts")
	}
}
