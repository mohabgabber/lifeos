package main

import (
	"encoding/json"
	"testing"
)

func TestOfflineBranchPreservation(t *testing.T) {
	first := experienceHead{ID: "journey1", Head: "version1", State: json.RawMessage(`{"scene":"choice"}`)}
	left := experienceHead{ID: first.ID, Head: "version2", Base: first.Head, State: json.RawMessage(`{"route":0}`)}
	right := experienceHead{ID: first.ID, Head: "version3", Base: first.Head, State: json.RawMessage(`{"route":1}`)}
	var saves []experienceHead
	for _, v := range []experienceHead{first, left, right, right} {
		var err error
		saves, err = mergeExperience(saves, v)
		if err != nil {
			t.Fatal(err)
		}
	}
	if len(saves) != 2 || saves[0].Head != left.Head || saves[1].Head != right.Head || saves[0].ID == saves[1].ID {
		t.Fatal(saves)
	}
	if _, e := mergeExperience(saves, experienceHead{}); e == nil {
		t.Fatal("accepted empty checkpoint")
	}
}
func TestStudyStagesUseIndependentApplicationAndRecall(t *testing.T) {
	if (studyEvidence{}).stage(true) != "Discovered" {
		t.Fatal("reading alone advanced mastery")
	}
	m := studyEvidence{Graded: 2, Correct: 2, Applied: 2}
	if m.stage(true) != "Practiced" {
		t.Fatal("immediate recall counted as delayed")
	}
	m.Delayed = 4
	m.Recalled = 4
	if m.stage(true) != "Mastered" {
		t.Fatal("missing evidence")
	}
	m.Lapses = 5
	if m.stage(true) == "Mastered" {
		t.Fatal("ignored repeated lapses")
	}
}
func TestActivityContract(t *testing.T) {
	a := learnActivity{1, "trial", "rates", "Heading", "Explain", "Predict", "Example", "Consider", "Change", "Solution", "conditional"}
	if !a.valid("# Heading") || a.valid("# Unrelated") {
		t.Fatal("activity anchor")
	}
	a.Model = "run-script"
	if a.valid("# Heading") {
		t.Fatal("accepted untrusted activity")
	}
}
func TestAcademyArticleRetirementScopedAndRepeatable(t *testing.T) {
	db := financeTestDatabase(t)
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	run := func(q string) {
		t.Helper()
		if _, e := tx.Exec(q); e != nil {
			t.Fatal(e)
		}
	}
	run("ALTER TABLE lifeos_item DROP CONSTRAINT IF EXISTS no_retired_academy_articles")
	run(`INSERT INTO lifeos_item(app,owner,id,kind,payload) VALUES
 ('learning','one','retire-test-1','wiki','abc'),('learning','one','retire-test-2','course','abc'),
 ('learning','one','retire-test-3','study-link','abc'),('learning','one','retire-test-4','progress','abc'),
 ('learning','one','retire-test-5','reviews','abc'),('music','one','retire-test-1','wiki','abc')`)
	for range 2 {
		run(retireAcademyArticles)
	}
	var ok bool
	if err = tx.QueryRow("SELECT count(*)=5 AND sum(octet_length(payload))=15 AND count(*) FILTER(WHERE app='learning' AND kind='wiki')=0 FROM lifeos_item WHERE id LIKE 'retire-test-%'").Scan(&ok); err != nil || !ok {
		t.Fatal("unexpected retirement result", err)
	}
	if _, e := tx.Exec("INSERT INTO lifeos_item(app,owner,id,kind,payload) VALUES('learning','one','stale','wiki','abc')"); e == nil {
		t.Fatal("stale client repopulated retired data")
	}
}

func TestAcademyCalendarAndEnhancement(t *testing.T) {
	plan := studyGoal{Rest: []int{6, 7}, Daily: 20}
	date, n, rest := plan.calendar("2026-01-03", 6, 9)
	if !rest || date != "2026-01-12" || n != 5 || (studyGoal{Rest: []int{4, 4}}).validRest() {
		t.Fatal(date, n, rest)
	}
	before := learnSnapshot{Course: learnCourse{Package: "fixture", Revision: 1, Title: "Study", Lessons: []learnLesson{{ID: "lesson", Title: "Conditional probability", Text: "# Conditional probability\n\nConsider two groups."}}}}
	_, preview, err := enhanceAcademy(before, nil, false)
	if err != nil || len(preview) != 1 {
		t.Fatal(err, preview)
	}
	after, _, err := enhanceAcademy(before, []string{"lesson"}, true)
	if err != nil || len(after.Questions) != 2 || after.Questions[0].Kind != "numeric" || before.Course.Lessons[0].Activity != nil || len(after.Cards) != 1 {
		t.Fatal(err, after)
	}
	q, r := after.Questions[0], after.Questions[1]
	after.Lessons[0].Guide = &learnGuide{Kind: "simulation", Evidence: "Check both groups", Milestone: "Two groups", Feedback: "Explain your inputs", Review: after.Cards[0].ID, Blueprint: []string{q.ID, r.ID}}
	if err = after.validate(nil); err != nil {
		t.Fatal(err)
	}
	order := linkedQuestions([]string{r.ID}, map[string]learnQuestion{q.ID: q, r.ID: r}, 1)
	if len(order) != 2 || order[0] != q.ID || order[1] != r.ID {
		t.Fatal(order)
	}
	after.Lessons[0].Guide.Review = "missing"
	if after.validate(nil) == nil {
		t.Fatal("dangling review")
	}
}

func TestReviewCoachProjectionAndFreshRetry(t *testing.T) {
	state, _ := json.Marshal(fields{"track": "deals", "engine": 1, "history": []fields{{"memo": "I recommend revising the bid.", "uncertainty": "Approval is pending", "decision": "Revise", "baseline": "Submitted 13", "revised": "Working 10", "private": "never sent"}}})
	raw, _ := json.Marshal([]experienceHead{{ID: "review11", Head: "version1", State: state}})
	row := appItem{Kind: "checkpoints-v1", Owned: true, Audience: "private", Data: raw}
	result, e := careerReviewSelection(row, "review11", "version1", 0)
	if e != nil || result.Memo == "" {
		t.Fatal(result, e)
	}
	if _, e = careerReviewSelection(row, "review11", "version2", 0); e == nil {
		t.Fatal("stale head accepted")
	}
	row.Owned = false
	if _, e = careerReviewSelection(row, "review11", "version1", 0); e == nil {
		t.Fatal("other account accepted")
	}
	old := learnAttempt{Seed: 17, Order: []string{"n"}, Revision: 2}
	next := old
	bank := map[string]learnQuestion{"n": {ID: "n", Kind: "numeric", Variants: []learnQuestionVariant{{Prompt: "A different example"}}}}
	old.chooseVariants(bank)
	next.chooseVariants(bank, old)
	if old.Variants["n"] == next.Variants["n"] {
		t.Fatal("repeated numerical example")
	}
}
