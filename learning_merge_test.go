package main

import (
	"fmt"
	"strings"
	"testing"
)

func TestAcademyMergeSubject(t *testing.T) {
	old := learnSnapshot{Header: learnHeader{Snapshot: "before", Mimes: map[string]string{"original": "application/pdf"}}, Course: learnCourse{Package: "degree", Revision: 1, Title: "Program", Lessons: []learnLesson{{ID: "first", Title: "Intro", File: "original"}, {ID: "second", Title: "Before", Text: "Before"}}}}
	data := learnBundle{Mimes: map[string]string{}, Course: learnCourse{Package: "degree", Revision: 2, Title: "Program", Lessons: []learnLesson{{ID: "second", Title: "Revised", Subject: "Markets", Module: "Rates", Text: "Rates"}, {ID: "new", Title: "Review", Text: "Review", Requires: []string{"second"}}}}}
	for i := range 1600 {
		data.Course.Cards = append(data.Course.Cards, learnCard{ID: fmt.Sprintf("c%d", i), Lesson: "second", Deck: "Practice", Front: strings.Repeat("Question ", 95), Back: "A"})
	}
	sources, err := mergeCourse(old, &data)
	if err != nil || sources["original"] != "before" || len(data.Course.Lessons) != 3 || data.Course.Lessons[1].Section != "Markets › Rates" || old.Course.Lessons[1].Title != "Before" {
		t.Fatalf("merge failed: %v", err)
	}
	if _, err = mergeCourse(learnSnapshot{Course: data.Course}, &data); err == nil {
		t.Fatal("stale revision accepted")
	}
}
