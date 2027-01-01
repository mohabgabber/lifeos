package main

import (
	"slices"
	"testing"
	"time"
)

func TestAdaptiveQuizOrdersMissesAndKeepsSeededTies(t *testing.T) {
	bank := map[string]learnQuestion{
		"miss":    {Kind: "numeric", Topic: "Advanced"},
		"weak1":   {Kind: "single", Topic: "Review"},
		"weak2":   {Kind: "truefalse", Topic: "Review"},
		"hard":    {Kind: "matching", Topic: "Review"},
		"easy":    {Kind: "single", Topic: "Advanced"},
		"stretch": {Kind: "matching", Topic: "Advanced"},
	}
	report := learnPerformance{Topics: []learnTopicScore{
		{Name: "Review", learnTotals: learnTotals{Graded: 4, Points: 1}},
		{Name: "Advanced", learnTotals: learnTotals{Graded: 5, Points: 5}},
	}, missedIDs: map[string]bool{"miss": true}}
	input := []string{"weak2", "easy", "weak1", "stretch", "hard", "miss"}
	adaptQuiz(input, bank, report)
	if !slices.Equal(input, []string{"miss", "weak2", "weak1", "hard", "stretch", "easy"}) {
		t.Fatalf("incorrect adaptation %v", input)
	}
	if preferredTier(learnTotals{Graded: 2, Points: 2}) != 0 || preferredTier(learnTotals{Graded: 4, Points: 3}) != 1 {
		t.Fatal("difficulty changed without sufficient evidence")
	}
}
func TestStudyEvidenceUnifiesTopicsButNotUnlabelledItems(t *testing.T) {
	evidenceMap := map[string]*evidence{}
	evidenceFor(evidenceMap, " Money  supply ", "1", .5)
	evidenceFor(evidenceMap, "money supply", "2", 1)
	evidenceFor(evidenceMap, "", "1", .5)
	evidenceFor(evidenceMap, "", "2", .5)
	x := evidenceMap["money supply"]
	if len(evidenceMap) != 3 || x == nil || len(x.courses) != 2 || x.n != 2 || x.points != 1.5 {
		t.Fatal("incorrect topic evidence")
	}
}
func TestStudyPlanSchedulePrivateVersionedAndReadOnly(t *testing.T) {
	t.Setenv("LIFEOS_SECURITY_KEY", randomID())
	db := financeTestDatabase(t)
	call := settingsClient(t, &server{db: db, zone: time.UTC, passwordSlots: make(chan struct{}, 2)})
	course := call("one", "v1/learning/save", fields{"course": sampleCourse(t)}, 200)["id"]
	path := "v1/learning/academy"
	date := time.Now().UTC().AddDate(0, 0, 7).Format(time.DateOnly)
	save := fields{"action": "examGoal", "version": 0, "id": course, "goal": fields{"daily": 15, "examDay": date}}
	call("one", path, save, 200)
	call("one", path, save, 409)
	for range 2 {
		rows := call("one", path, fields{"action": "studyPlan"}, 200)["courses"].([]any)
		if len(rows) != 1 {
			t.Fatalf("course missing in study plan %v", rows)
		}
		row := rows[0].(fields)
		if row["version"] != float64(1) || row["daily"] != float64(15) || row["examDay"] != date {
			t.Fatalf("schedule changed %v", row)
		}
	}
	if rows := call("two", path, fields{"action": "studyPlan"}, 200)["courses"].([]any); len(rows) != 0 {
		t.Fatal("study plan leaked")
	}
}
