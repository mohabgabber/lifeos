package academy

import (
	academymodel "lifeos/backend/academy/model"
	"testing"
)

func TestAcademyFlowEnhancement(t *testing.T) {
	lesson := academymodel.LearnLesson{ID: "pipeline", Title: "States", Text: "~~~diagram\nIntake --> Analysis --> Review\n~~~"}
	activity, _, question := academymodel.AcademyProposal(lesson)
	if activity == nil || !activity.Valid(lesson.Text) || !question.Valid() || question.Diagram != "flow" ||
		question.Grade([]string{"Intake", "Analysis", "Review"}) != 1 {
		t.Fatal(activity, question)
	}
	if labels, _ := academymodel.AcademyFlow("~~~diagram\nIntake --> Analysis --> Intake\n~~~"); len(labels) != 0 {
		t.Fatal("A loop is not an unambiguous ordering")
	}
}

func TestAcademyTermEnhancement(t *testing.T) {
	lesson := academymodel.LearnLesson{ID: "memorize", Title: "Materials", Text: "Density: mass divided by volume.\n**Pressure** means force divided by area."}
	activity, card, question := academymodel.AcademyProposal(lesson)
	if activity == nil || !activity.Valid(lesson.Text) || card.Lesson != lesson.ID || !question.Valid() || question.Kind != "matching" ||
		question.Grade([]string{"Density", "Pressure"}) != 1 || question.Grade(question.Options) != 0 {
		t.Fatal(activity, question)
	}
	lesson.Text += "\nDensity: a second ambiguous definition."
	_, _, question = academymodel.AcademyProposal(lesson)
	if question.Kind != "fill" || question.Grade([]string{"Pressure"}) != 1 || question.Grade([]string{"Density"}) != 0 {
		t.Fatal(question)
	}
}
