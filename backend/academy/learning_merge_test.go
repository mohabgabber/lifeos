package academy

import (
	"fmt"
	academymodel "lifeos/backend/academy/model"
	"strings"
	"testing"
)

func TestAcademyMergeSubject(t *testing.T) {
	old := academymodel.LearnSnapshot{Header: academymodel.LearnHeader{Snapshot: "before", Mimes: map[string]string{"original": "application/pdf"}}, Course: academymodel.LearnCourse{Package: "degree", Revision: 1, Title: "Program", Lessons: []academymodel.LearnLesson{{ID: "first", Title: "Intro", File: "original"}, {ID: "second", Title: "Before", Text: "Before"}}}}
	data := academymodel.LearnBundle{Mimes: map[string]string{}, Course: academymodel.LearnCourse{Package: "degree", Revision: 2, Title: "Program", Lessons: []academymodel.LearnLesson{{ID: "second", Title: "Revised", Subject: "Markets", Module: "Rates", Text: "Rates"}, {ID: "new", Title: "Review", Text: "Review", Requires: []string{"second"}}}}}
	for i := range 1600 {
		data.Course.Cards = append(data.Course.Cards, academymodel.LearnCard{ID: fmt.Sprintf("c%d", i), Lesson: "second", Deck: "Practice", Front: strings.Repeat("Question ", 95), Back: "A"})
	}
	sources, err := academymodel.MergeCourse(old, &data)
	if err != nil || sources["original"] != "before" || len(data.Course.Lessons) != 3 || data.Course.Lessons[1].Section != "Markets › Rates" || old.Course.Lessons[1].Title != "Before" {
		t.Fatalf("merge failed: %v", err)
	}
	if _, err = academymodel.MergeCourse(academymodel.LearnSnapshot{Course: data.Course}, &data); err == nil {
		t.Fatal("stale revision accepted")
	}
}
