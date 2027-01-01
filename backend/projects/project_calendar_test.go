package projects

import (
	dailymodel "lifeos/backend/daily/model"
	"lifeos/backend/internal/platform"
	projectsmodel "lifeos/backend/projects/model"
	"testing"
	"time"
)

func TestProjectCalendarRules(t *testing.T) {
	loc, e := time.LoadLocation("America/New_York")
	if e != nil {
		t.Fatal(e)
	}
	today := time.Date(2028, 1, 31, 11, 0, 0, 0, loc)
	item := projectsmodel.ProjectTaskNew("Model")
	item.Due = "2028-01-31"
	item.DueTime, item.DueZone = "17:00", loc.String()
	item.Weekdays = "35"
	item.WorkWeek = "12345"
	item.Holidays = "2028-02-01, 2028-02-29"
	item.Interval = 3
	for rule, want := range map[string]string{"Monthly": "2028-02-29", "Last working day": "2028-02-28", "Working days": "2028-02-02", "Selected weekdays": "2028-02-02", "After completion": "2028-02-03"} {
		item.Repeat = rule
		got, err := item.NextDate(today)
		if err != nil || got != want {
			t.Errorf("%s = %v %v, want %s", rule, got, err, want)
		}
	}
	item.Due = "2026-03-08"
	item.DueTime = "02:30"
	if item.ValidSchedule() {
		t.Fatal("nonexistent local deadline accepted")
	}
}

func TestProjectSeriesUndoProtectsEdits(t *testing.T) {
	p := projectsmodel.ProjectNew()
	item := projectsmodel.ProjectTaskNew("Report")
	item.Due = "2030-01-01"
	item.Repeat = "Weekly"
	p.Tasks = []projectsmodel.ProjectTask{item}
	if err := p.Stage(&p.Tasks[0], "Done"); err != nil {
		t.Fatal(err)
	}
	copy := p.Tasks[1]
	p.Tasks[1].Title = "Updated"
	if p.Stage(&p.Tasks[0], "Ready") == nil || len(p.Tasks) != 2 {
		t.Fatal("removed an edited successor")
	}
	p.Tasks[1] = copy
	if err := p.Stage(&p.Tasks[0], "Ready"); err != nil || len(p.Tasks) != 1 || p.Tasks[0].Repeat != "Weekly" {
		t.Fatal(err, p.Tasks)
	}
	if err := p.Stage(&p.Tasks[0], "Done"); err != nil || p.Tasks[1].ID != copy.ID {
		t.Fatal("unstable occurrence identity")
	}
}

func TestProjectPlacementAndSingleOccurrence(t *testing.T) {
	a, b, c := projectsmodel.ProjectTaskNew("A"), projectsmodel.ProjectTaskNew("B"), projectsmodel.ProjectTaskNew("C")
	b.Due = "2026-07-05"
	b.Repeat = "Weekly"
	b.Future = b.Schedule()
	b.Title = "One-off title"
	b.Due = "2026-07-06"
	p := projectsmodel.ProjectData{Tasks: []projectsmodel.ProjectTask{a, b, c}}
	if e := p.PlaceCard(c.ID, b.ID); e != nil || p.Tasks[1].ID != c.ID {
		t.Fatal("placement", e)
	}
	if e := p.PlaceCard(a.ID, ""); e != nil || p.Tasks[2].ID != a.ID {
		t.Fatal("tail", e)
	}
	if err := p.RepeatTask(p.Task(b.ID), time.Date(2026, 7, 6, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	next := p.Task(p.Task(b.ID).Successor)
	if next == nil || next.Due != "2026-07-12" || next.Title != "B" || next.Future != nil || p.Task(b.ID).Title != "One-off title" {
		t.Fatal(next)
	}
}

func TestProjectTodayPriorityEligibility(t *testing.T) {
	now := time.Date(2026, 5, 1, 9, 0, 0, 0, time.UTC)
	p := ProjectRecord{ProjectData: projectsmodel.ProjectNew(), X: platform.AppItem{Owner: "owner", Owned: true}}
	due := projectsmodel.ProjectTaskNew("Report")
	due.Due = "2026-05-01"
	blocked := projectsmodel.ProjectTaskNew("Approve")
	blocked.Dependency = due.ID
	blocked.Due = due.Due
	future := projectsmodel.ProjectTaskNew("Future")
	future.Start = "2026-05-04"
	future.Due = "2026-12-01"
	distant := projectsmodel.ProjectTaskNew("Distant")
	distant.Due = "2026-08-01"
	overdue := projectsmodel.ProjectTaskNew("Invoice")
	overdue.Due = "2026-04-30"
	p.Tasks = []projectsmodel.ProjectTask{blocked, future, distant, overdue, due}
	page := dailymodel.PlanPage{}
	projectToday(&page, []ProjectRecord{p}, "owner", dailymodel.PlanValues{}, now)
	if len(page.Groups) != 1 || page.Groups[0].Name != "Priorities" || len(page.Groups[0].Rows) != 2 || page.Groups[0].Rows[0].Title != due.Title || page.Groups[0].Rows[1].Title != overdue.Title {
		t.Fatalf("Unexpected personal priorities: %+v", page.Groups)
	}
}
