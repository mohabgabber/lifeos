package academy

import (
	academymodel "lifeos/backend/academy/model"
	"strings"
	"testing"
)

func TestTutorLimitsSourcesAndRequiresConsent(t *testing.T) {
	c := academymodel.LearnCourse{Revision: 3, Lessons: []academymodel.LearnLesson{{ID: "a", Text: "private\n\nselected"}, {ID: "b", Text: "requires first", Requires: []string{"a"}}}}
	in := academymodel.TutorRequest{Lesson: "a", Mode: "hint", Revision: 3, Question: "why", Passages: []academymodel.TutorPassage{{Lesson: "a", Index: 1}}}
	if _, _, e := academymodel.TutorPrompt(in, c, academymodel.LearnProgress{}); e == nil {
		t.Fatal("without consent")
	}
	in.Cloud = true
	_, prompt, e := academymodel.TutorPrompt(in, c, academymodel.LearnProgress{})
	if e != nil || strings.Contains(prompt, "private") || !strings.Contains(prompt, "selected") {
		t.Fatal(prompt, e)
	}
	in.Passages[0] = academymodel.TutorPassage{Lesson: "b"}
	p := academymodel.LearnProgress{Done: map[string]bool{"a": true}}
	if _, _, e := academymodel.TutorPrompt(in, c, p); e == nil {
		t.Fatal("another lesson outside comparison")
	}
	in.Mode = "compare"
	if _, _, e := academymodel.TutorPrompt(in, c, academymodel.LearnProgress{}); e == nil {
		t.Fatal("locked lesson")
	}
	if _, _, e := academymodel.TutorPrompt(in, c, p); e != nil {
		t.Fatal(e)
	}
	in.Revision = 1
	if _, _, e := academymodel.TutorPrompt(in, c, p); e == nil {
		t.Fatal("stale revision")
	}
}
