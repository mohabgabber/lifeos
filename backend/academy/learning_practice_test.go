package academy

import (
	"encoding/json"
	academymodel "lifeos/backend/academy/model"
	"math"
	"strings"
	"testing"
)

func TestPracticeRetentionHistory(t *testing.T) {
	first := academymodel.ReviewEvent{ID: "one", Algorithm: academymodel.LearnFSRS, Card: "test", Day: "2026-12-01", Grade: "Easy"}
	old, err := academymodel.ReplayReviews([]academymodel.ReviewEvent{first})
	if err != nil {
		t.Fatal(err)
	}
	preview, err := academymodel.ReplayReviews([]academymodel.ReviewEvent{first}, 97)
	if err != nil || preview.Cards["test"].Due != old.Cards["test"].Due || preview.Cards["test"].Next["Good"] >= old.Cards["test"].Next["Good"] {
		t.Fatalf("invalid retention projection %+v vs %+v", preview, old)
	}
	strict := first
	strict.Retention = 97
	shorter, err := academymodel.ReplayReviews([]academymodel.ReviewEvent{strict}, 97)
	if err != nil || shorter.Cards["test"].Interval >= old.Cards["test"].Interval {
		t.Fatal("stricter recall should shorten future intervals")
	}
	second := academymodel.ReviewEvent{ID: "two", Algorithm: academymodel.LearnFSRS, Card: "test", Day: "2026-12-10", Grade: "Again", Retention: 97}
	sameDay := academymodel.ReviewEvent{ID: "three", Algorithm: academymodel.LearnFSRS, Card: "test", Day: "2026-12-10", Grade: "Good", Retention: 97}
	later := academymodel.ReviewEvent{ID: "four", Algorithm: academymodel.LearnFSRS, Card: "test", Day: "2026-12-14", Grade: "Good", Retention: 97}
	d, err := academymodel.ReplayReviews([]academymodel.ReviewEvent{first, second, sameDay, later}, 97)
	s := d.Cards["test"]
	if err != nil || s.Delayed != 2 || s.Recalled != 1 || s.Lapses != 1 {
		t.Fatalf("delayed recall %+v", s)
	}
	floor := academymodel.RecallEvidence(s)
	s.Recalled++
	if academymodel.RecallEvidence(s) <= floor {
		t.Fatal("later recall did not affect mastery")
	}
	for _, i := range []int{0, 75, 79, 98, 100} {
		if academymodel.ValidLearnRetention(i) {
			t.Fatalf("invalid target %d", i)
		}
	}
}

func TestPracticeVariantKeyIsolation(t *testing.T) {
	q := academymodel.LearnQuestion{Kind: "numeric", Prompt: "Base", Answers: []string{"3"}, Variants: []academymodel.LearnQuestionVariant{{Prompt: "Different", Answers: []string{"7"}, Explanation: "variant solution", Tolerance: 0.1}}}
	if !q.Valid() || q.Variant(1).Grade([]string{"7.01"}) != 1 || q.Variant(1).Grade([]string{"3"}) != 0 {
		t.Fatal("variant key")
	}
	bank := map[string]academymodel.LearnQuestion{"q": q}
	found := false
	for seed := range 50 {
		exam := academymodel.LearnAttempt{Seed: int64(seed), Order: []string{"q"}}
		exam.ChooseVariants(bank)
		if exam.Variants["q"] == 0 {
			continue
		}
		found = true
		b, _ := json.Marshal(exam)
		if exam.Prompts["q"] != "Different" || strings.Contains(string(b), "solution") || strings.Contains(string(b), "\"7\"") {
			t.Fatal(string(b))
		}
		var saved academymodel.LearnAttempt
		if json.Unmarshal(b, &saved) != nil || q.Variant(saved.Variants["q"]).Prompt != saved.Prompts["q"] {
			t.Fatal("failed to resume variant")
		}
	}
	if !found {
		t.Fatal("no variants")
	}
	q.Variants[0].Tolerance = math.Inf(1)
	if q.Valid() {
		t.Fatal("infinite tolerance")
	}
}

func TestPracticeOrderAndManual(t *testing.T) {
	q := academymodel.LearnQuestion{Kind: "ordering", Prompt: "Sequence", Options: []string{"B", "C", "A"}, Answers: []string{"A", "B", "C"}}
	if !q.Valid() || q.Grade([]string{"A", "C", "B"}) != 1.0/3 || q.Grade(q.Answers) != 1 {
		t.Fatal("position grading")
	}
	q.Answers[0] = "B"
	if q.Valid() {
		t.Fatal("duplicate order accepted")
	}
	for _, kind := range []string{"python", "spreadsheet", "reasoning", "case", "chart"} {
		q := academymodel.LearnQuestion{Kind: kind, Prompt: "Explain", Answers: []string{"reference"}, Left: []string{"A", "B"}, Options: []string{"10", "10"}}
		if kind != "chart" {
			q.Left = nil
			q.Options = nil
		}
		if !q.Valid() || !q.Manual() || q.Grade(q.Answers) != 0 {
			t.Fatal(kind)
		}
		if kind == "chart" {
			q.Options[0] = "Infinity"
			if q.Valid() {
				t.Fatal("infinite data accepted")
			}
		}
	}
}

func TestPracticeDeduplicatesOnlyUnseen(t *testing.T) {
	cards := []academymodel.LearnCard{{ID: "a", Front: "front", Back: "back", Reverse: true}, {ID: "b", Front: "front", Back: "back", Reverse: true}, {ID: "c", Front: "front", Back: "back", Deck: "Elsewhere", Reverse: true}}
	var d academymodel.LearnDeck
	d.HideDuplicates(cards)
	if len(d.Hidden) != 2 || !d.Hidden["b"] || !d.Hidden["b:reverse"] {
		t.Fatal(d.Hidden)
	}
	d.Cards = map[string]academymodel.LearnSchedule{"b:reverse": {Interval: 1}}
	d.HideDuplicates(cards)
	if len(d.Hidden) != 2 || !d.Hidden["a"] || d.Hidden["b"] {
		t.Fatal(d.Hidden)
	}
	d.Cards["a"] = academymodel.LearnSchedule{Interval: 1}
	d.HideDuplicates(cards)
	if len(d.Hidden) != 0 {
		t.Fatal(d.Hidden)
	}
}
