package main

import (
	"encoding/json"
	"math"
	"strings"
	"testing"
)

func TestPracticeRetentionHistory(t *testing.T) {
	first := reviewEvent{ID: "one", Algorithm: learnFSRS, Card: "test", Day: "2026-12-01", Grade: "Easy"}
	old, err := replayReviews([]reviewEvent{first})
	if err != nil {
		t.Fatal(err)
	}
	preview, err := replayReviews([]reviewEvent{first}, 97)
	if err != nil || preview.Cards["test"].Due != old.Cards["test"].Due || preview.Cards["test"].Next["Good"] >= old.Cards["test"].Next["Good"] {
		t.Fatalf("invalid retention projection %+v vs %+v", preview, old)
	}
	strict := first
	strict.Retention = 97
	shorter, err := replayReviews([]reviewEvent{strict}, 97)
	if err != nil || shorter.Cards["test"].Interval >= old.Cards["test"].Interval {
		t.Fatal("stricter recall should shorten future intervals")
	}
	second := reviewEvent{ID: "two", Algorithm: learnFSRS, Card: "test", Day: "2026-12-10", Grade: "Again", Retention: 97}
	sameDay := reviewEvent{ID: "three", Algorithm: learnFSRS, Card: "test", Day: "2026-12-10", Grade: "Good", Retention: 97}
	later := reviewEvent{ID: "four", Algorithm: learnFSRS, Card: "test", Day: "2026-12-14", Grade: "Good", Retention: 97}
	d, err := replayReviews([]reviewEvent{first, second, sameDay, later}, 97)
	s := d.Cards["test"]
	if err != nil || s.Delayed != 2 || s.Recalled != 1 || s.Lapses != 1 {
		t.Fatalf("delayed recall %+v", s)
	}
	floor := recallEvidence(s)
	s.Recalled++
	if recallEvidence(s) <= floor {
		t.Fatal("later recall did not affect mastery")
	}
	for _, i := range []int{0, 75, 79, 98, 100} {
		if validLearnRetention(i) {
			t.Fatalf("invalid target %d", i)
		}
	}
}
func TestPracticeVariantKeyIsolation(t *testing.T) {
	q := learnQuestion{Kind: "numeric", Prompt: "Base", Answers: []string{"3"}, Variants: []learnQuestionVariant{{Prompt: "Different", Answers: []string{"7"}, Explanation: "variant solution", Tolerance: 0.1}}}
	if !q.valid() || q.variant(1).grade([]string{"7.01"}) != 1 || q.variant(1).grade([]string{"3"}) != 0 {
		t.Fatal("variant key")
	}
	bank := map[string]learnQuestion{"q": q}
	found := false
	for seed := range 50 {
		exam := learnAttempt{Seed: int64(seed), Order: []string{"q"}}
		exam.chooseVariants(bank)
		if exam.Variants["q"] == 0 {
			continue
		}
		found = true
		b, _ := json.Marshal(exam)
		if exam.Prompts["q"] != "Different" || strings.Contains(string(b), "solution") || strings.Contains(string(b), "\"7\"") {
			t.Fatal(string(b))
		}
		var saved learnAttempt
		if json.Unmarshal(b, &saved) != nil || q.variant(saved.Variants["q"]).Prompt != saved.Prompts["q"] {
			t.Fatal("failed to resume variant")
		}
	}
	if !found {
		t.Fatal("no variants")
	}
	q.Variants[0].Tolerance = math.Inf(1)
	if q.valid() {
		t.Fatal("infinite tolerance")
	}
}
func TestPracticeOrderAndManual(t *testing.T) {
	q := learnQuestion{Kind: "ordering", Prompt: "Sequence", Options: []string{"B", "C", "A"}, Answers: []string{"A", "B", "C"}}
	if !q.valid() || q.grade([]string{"A", "C", "B"}) != 1.0/3 || q.grade(q.Answers) != 1 {
		t.Fatal("position grading")
	}
	q.Answers[0] = "B"
	if q.valid() {
		t.Fatal("duplicate order accepted")
	}
	for _, kind := range []string{"python", "spreadsheet", "reasoning", "case", "chart"} {
		q := learnQuestion{Kind: kind, Prompt: "Explain", Answers: []string{"reference"}, Left: []string{"A", "B"}, Options: []string{"10", "10"}}
		if kind != "chart" {
			q.Left = nil
			q.Options = nil
		}
		if !q.valid() || !q.manual() || q.grade(q.Answers) != 0 {
			t.Fatal(kind)
		}
		if kind == "chart" {
			q.Options[0] = "Infinity"
			if q.valid() {
				t.Fatal("infinite data accepted")
			}
		}
	}
}

func TestPracticeDeduplicatesOnlyUnseen(t *testing.T) {
	cards := []learnCard{{ID: "a", Front: "front", Back: "back", Reverse: true}, {ID: "b", Front: "front", Back: "back", Reverse: true}, {ID: "c", Front: "front", Back: "back", Deck: "Elsewhere", Reverse: true}}
	var d learnDeck
	d.hideDuplicates(cards)
	if len(d.Hidden) != 2 || !d.Hidden["b"] || !d.Hidden["b:reverse"] {
		t.Fatal(d.Hidden)
	}
	d.Cards = map[string]learnSchedule{"b:reverse": {Interval: 1}}
	d.hideDuplicates(cards)
	if len(d.Hidden) != 2 || !d.Hidden["a"] || d.Hidden["b"] {
		t.Fatal(d.Hidden)
	}
	d.Cards["a"] = learnSchedule{Interval: 1}
	d.hideDuplicates(cards)
	if len(d.Hidden) != 0 {
		t.Fatal(d.Hidden)
	}
}
