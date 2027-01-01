package academy

import (
	academymodel "lifeos/backend/academy/model"
	"slices"
	"testing"
)

func TestAdaptiveQuizOrdersMissesAndKeepsSeededTies(t *testing.T) {
	bank := map[string]academymodel.LearnQuestion{
		"miss":    {Kind: "numeric", Topic: "Advanced"},
		"weak1":   {Kind: "single", Topic: "Review"},
		"weak2":   {Kind: "truefalse", Topic: "Review"},
		"hard":    {Kind: "matching", Topic: "Review"},
		"easy":    {Kind: "single", Topic: "Advanced"},
		"stretch": {Kind: "matching", Topic: "Advanced"},
	}
	report := academymodel.LearnPerformance{Topics: []academymodel.LearnTopicScore{
		{Name: "Review", LearnTotals: academymodel.LearnTotals{Graded: 4, Points: 1}},
		{Name: "Advanced", LearnTotals: academymodel.LearnTotals{Graded: 5, Points: 5}},
	}, MissedIDs: map[string]bool{"miss": true}}
	input := []string{"weak2", "easy", "weak1", "stretch", "hard", "miss"}
	academymodel.AdaptQuiz(input, bank, report)
	if !slices.Equal(input, []string{"miss", "weak2", "weak1", "hard", "stretch", "easy"}) {
		t.Fatalf("incorrect adaptation %v", input)
	}
	if academymodel.PreferredTier(academymodel.LearnTotals{Graded: 2, Points: 2}) != 0 || academymodel.PreferredTier(academymodel.LearnTotals{Graded: 4, Points: 3}) != 1 {
		t.Fatal("difficulty changed without sufficient evidence")
	}
}

func TestStudyEvidenceUnifiesTopicsButNotUnlabelledItems(t *testing.T) {
	evidenceMap := map[string]*academymodel.Evidence{}
	academymodel.EvidenceFor(evidenceMap, " Money  supply ", "1", .5)
	academymodel.EvidenceFor(evidenceMap, "money supply", "2", 1)
	academymodel.EvidenceFor(evidenceMap, "", "1", .5)
	academymodel.EvidenceFor(evidenceMap, "", "2", .5)
	x := evidenceMap["money supply"]
	if len(evidenceMap) != 3 || x == nil || len(x.Courses) != 2 || x.N != 2 || x.Points != 1.5 {
		t.Fatal("incorrect topic evidence")
	}
}
