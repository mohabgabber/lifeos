package main

import (
	"testing"
	"time"
)

func TestProjectCalendarRules(t *testing.T) {
	loc, e := time.LoadLocation("America/New_York")
	if e != nil {
		t.Fatal(e)
	}
	today := time.Date(2028, 1, 31, 11, 0, 0, 0, loc)
	item := projectTaskNew("Model")
	item.Due = "2028-01-31"
	item.DueTime, item.DueZone = "17:00", loc.String()
	item.Weekdays = "35"
	item.WorkWeek = "12345"
	item.Holidays = "2028-02-01, 2028-02-29"
	item.Interval = 3
	for rule, want := range map[string]string{"Monthly": "2028-02-29", "Last working day": "2028-02-28", "Working days": "2028-02-02", "Selected weekdays": "2028-02-02", "After completion": "2028-02-03"} {
		item.Repeat = rule
		got, err := item.nextDate(today)
		if err != nil || got != want {
			t.Errorf("%s = %v %v, want %s", rule, got, err, want)
		}
	}
	item.Due = "2026-03-08"
	item.DueTime = "02:30"
	if item.validSchedule() {
		t.Fatal("nonexistent local deadline accepted")
	}
}
func TestProjectSeriesUndoProtectsEdits(t *testing.T) {
	p := projectNew()
	item := projectTaskNew("Report")
	item.Due = "2030-01-01"
	item.Repeat = "Weekly"
	p.Tasks = []projectTask{item}
	if err := p.stage(&p.Tasks[0], "Done"); err != nil {
		t.Fatal(err)
	}
	copy := p.Tasks[1]
	p.Tasks[1].Title = "Updated"
	if p.stage(&p.Tasks[0], "Ready") == nil || len(p.Tasks) != 2 {
		t.Fatal("removed an edited successor")
	}
	p.Tasks[1] = copy
	if err := p.stage(&p.Tasks[0], "Ready"); err != nil || len(p.Tasks) != 1 || p.Tasks[0].Repeat != "Weekly" {
		t.Fatal(err, p.Tasks)
	}
	if err := p.stage(&p.Tasks[0], "Done"); err != nil || p.Tasks[1].ID != copy.ID {
		t.Fatal("unstable occurrence identity")
	}
}

func TestProjectPlacementAndSingleOccurrence(t *testing.T) {
	a, b, c := projectTaskNew("A"), projectTaskNew("B"), projectTaskNew("C")
	b.Due = "2026-07-05"
	b.Repeat = "Weekly"
	b.Future = b.schedule()
	b.Title = "One-off title"
	b.Due = "2026-07-06"
	p := projectData{Tasks: []projectTask{a, b, c}}
	if e := p.placeCard(c.ID, b.ID); e != nil || p.Tasks[1].ID != c.ID {
		t.Fatal("placement", e)
	}
	if e := p.placeCard(a.ID, ""); e != nil || p.Tasks[2].ID != a.ID {
		t.Fatal("tail", e)
	}
	if err := p.repeatTask(p.task(b.ID), time.Date(2026, 7, 6, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	next := p.task(p.task(b.ID).Successor)
	if next == nil || next.Due != "2026-07-12" || next.Title != "B" || next.Future != nil || p.task(b.ID).Title != "One-off title" {
		t.Fatal(next)
	}
}

func TestProjectTodayPriorityEligibility(t *testing.T) {
	now := time.Date(2026, 5, 1, 9, 0, 0, 0, time.UTC)
	p := projectRecord{projectData: projectNew(), x: appItem{owner: "owner", Owned: true}}
	due := projectTaskNew("Report")
	due.Due = "2026-05-01"
	blocked := projectTaskNew("Approve")
	blocked.Dependency = due.ID
	blocked.Due = due.Due
	future := projectTaskNew("Future")
	future.Start = "2026-05-04"
	future.Due = "2026-12-01"
	distant := projectTaskNew("Distant")
	distant.Due = "2026-08-01"
	overdue := projectTaskNew("Invoice")
	overdue.Due = "2026-04-30"
	p.Tasks = []projectTask{blocked, future, distant, overdue, due}
	page := planPage{}
	projectToday(&page, []projectRecord{p}, "owner", planValues{}, now)
	if len(page.Groups) != 1 || page.Groups[0].Name != "Priorities" || len(page.Groups[0].Rows) != 2 || page.Groups[0].Rows[0].Title != due.Title || page.Groups[0].Rows[1].Title != overdue.Title {
		t.Fatalf("Unexpected personal priorities: %+v", page.Groups)
	}
}
