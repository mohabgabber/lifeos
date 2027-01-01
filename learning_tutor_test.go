package main

import (
	"strings"
	"testing"
)

func TestTutorLimitsSourcesAndRequiresConsent(t *testing.T) {
	c := learnCourse{Revision: 3, Lessons: []learnLesson{{ID: "a", Text: "private\n\nselected"}, {ID: "b", Text: "requires first", Requires: []string{"a"}}}}
	in := tutorRequest{Lesson: "a", Mode: "hint", Revision: 3, Question: "why", Passages: []tutorPassage{{Lesson: "a", Index: 1}}}
	if _, _, e := tutorPrompt(in, c, learnProgress{}); e == nil {
		t.Fatal("without consent")
	}
	in.Cloud = true
	_, prompt, e := tutorPrompt(in, c, learnProgress{})
	if e != nil || strings.Contains(prompt, "private") || !strings.Contains(prompt, "selected") {
		t.Fatal(prompt, e)
	}
	in.Passages[0] = tutorPassage{Lesson: "b"}
	p := learnProgress{Done: map[string]bool{"a": true}}
	if _, _, e := tutorPrompt(in, c, p); e == nil {
		t.Fatal("another lesson outside comparison")
	}
	in.Mode = "compare"
	if _, _, e := tutorPrompt(in, c, learnProgress{}); e == nil {
		t.Fatal("locked lesson")
	}
	if _, _, e := tutorPrompt(in, c, p); e != nil {
		t.Fatal(e)
	}
	in.Revision = 1
	if _, _, e := tutorPrompt(in, c, p); e == nil {
		t.Fatal("stale revision")
	}
}
