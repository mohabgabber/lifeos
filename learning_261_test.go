package main

import "testing"

func TestAcademyFlowEnhancement(t *testing.T) {
	lesson := learnLesson{ID: "pipeline", Title: "States", Text: "~~~diagram\nIntake --> Analysis --> Review\n~~~"}
	activity, _, question := academyProposal(lesson)
	if activity == nil || !activity.valid(lesson.Text) || !question.valid() || question.Diagram != "flow" ||
		question.grade([]string{"Intake", "Analysis", "Review"}) != 1 {
		t.Fatal(activity, question)
	}
	if labels, _ := academyFlow("~~~diagram\nIntake --> Analysis --> Intake\n~~~"); len(labels) != 0 {
		t.Fatal("A loop is not an unambiguous ordering")
	}
}

func TestAcademyTermEnhancement(t *testing.T) {
	lesson := learnLesson{ID: "memorize", Title: "Materials", Text: "Density: mass divided by volume.\n**Pressure** means force divided by area."}
	activity, card, question := academyProposal(lesson)
	if activity == nil || !activity.valid(lesson.Text) || card.Lesson != lesson.ID || !question.valid() || question.Kind != "matching" ||
		question.grade([]string{"Density", "Pressure"}) != 1 || question.grade(question.Options) != 0 {
		t.Fatal(activity, question)
	}
	lesson.Text += "\nDensity: a second ambiguous definition."
	_, _, question = academyProposal(lesson)
	if question.Kind != "fill" || question.grade([]string{"Pressure"}) != 1 || question.grade([]string{"Density"}) != 0 {
		t.Fatal(question)
	}
}
